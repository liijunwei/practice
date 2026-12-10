package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

const (
	TYPE_STRING     = '+'
	TYPE_ERROR      = '-'
	TYPE_INTEGER    = ':'
	TYPE_BULK       = '$'
	TYPE_ARRAY      = '*'
	TYPE_NULL       = '_'
	TYPE_BOOLEAN    = '#'
	TYPE_DOUBLE     = ','
	TYPE_BIG_NUMBER = '('
	TYPE_BULK_ERROR = '!'
	TYPE_VERBATIM   = '='
	TYPE_MAP        = '%'
	TYPE_ATTRIBUTE  = '|'
	TYPE_SET        = '~'
	TYPE_PUSH       = '>'
	TYPE_CHUNK      = ';'
	TYPE_END        = '.'
)

// RESP supports arbitrary nesting and mixed aggregate values.
// Array is used as the flattened element list for arrays, maps, sets and pushes.
type value struct {
	Typ        string
	Str        string
	Num        int64
	Bool       bool
	Float      float64
	Bulk       string
	Array      []value
	Attributes []value
	Streamed   bool
	NullKind   string
}

type resp struct {
	reader *bufio.Reader
}

type respWriter struct {
	writer io.Writer
}

func newResp(reader io.Reader) *resp {
	return &resp{reader: bufio.NewReader(reader)}
}

func newRespWriter(writer io.Writer) *respWriter {
	return &respWriter{writer: writer}
}

func (w *respWriter) write(v value) error {
	data, err := v.marshal()
	if err != nil {
		return err
	}

	n, err := w.writer.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}

func (r *resp) read() (value, error) {
	typ, err := r.reader.ReadByte()
	if err != nil {
		return value{}, err
	}

	switch typ {
	case TYPE_STRING:
		return r.readSimple("string")
	case TYPE_ERROR:
		return r.readSimple("error")
	case TYPE_INTEGER:
		return r.readInteger()
	case TYPE_BULK:
		return r.readBulk()
	case TYPE_ARRAY:
		return r.readAggregate("array", true, true)
	case TYPE_NULL:
		return r.readNull()
	case TYPE_BOOLEAN:
		return r.readBoolean()
	case TYPE_DOUBLE:
		return r.readDouble()
	case TYPE_BIG_NUMBER:
		return r.readBigNumber()
	case TYPE_BULK_ERROR:
		return r.readBulkError()
	case TYPE_VERBATIM:
		return r.readVerbatim()
	case TYPE_MAP:
		return r.readAggregate("map", true, false)
	case TYPE_ATTRIBUTE:
		return r.readAttributed()
	case TYPE_SET:
		return r.readAggregate("set", true, false)
	case TYPE_PUSH:
		return r.readAggregate("push", false, false)
	default:
		return value{}, fmt.Errorf("protocol error: unknown RESP type %q", typ)
	}
}

func (r *resp) readRequest() (value, error) {
	for {
		first, err := r.reader.Peek(1)
		if err != nil {
			return value{}, err
		}
		if first[0] == TYPE_ARRAY {
			return r.read()
		}

		line, _, err := r.readLine()
		if err != nil {
			return value{}, err
		}
		args, err := splitInlineCommand(string(line))
		if err != nil {
			return value{}, err
		}
		if len(args) == 0 {
			continue
		}

		items := make([]value, 0, len(args))
		for _, arg := range args {
			items = append(items, value{Typ: "bulk", Bulk: arg})
		}
		return value{Typ: "array", Array: items}, nil
	}
}

func splitInlineCommand(line string) ([]string, error) {
	var args []string
	var current strings.Builder
	var quote byte
	started := false

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if ch == '\\' {
				value, next, err := readInlineEscape(line, i)
				if err != nil {
					return nil, err
				}
				current.WriteByte(value)
				i = next
				continue
			}
			if ch == quote {
				quote = 0
				continue
			}
			current.WriteByte(ch)
			continue
		}

		switch ch {
		case ' ', '\t':
			if started {
				args = append(args, current.String())
				current.Reset()
				started = false
			}
		case '\\':
			value, next, err := readInlineEscape(line, i)
			if err != nil {
				return nil, err
			}
			current.WriteByte(value)
			started = true
			i = next
		case '"', '\'':
			if !started {
				quote = ch
				started = true
			} else {
				current.WriteByte(ch)
			}
		default:
			current.WriteByte(ch)
			started = true
		}
	}

	if quote != 0 {
		return nil, fmt.Errorf("protocol error: unterminated quote in inline command")
	}
	if started {
		args = append(args, current.String())
	}
	return args, nil
}

func readInlineEscape(line string, index int) (byte, int, error) {
	if index+1 >= len(line) {
		return 0, index, fmt.Errorf("protocol error: unfinished inline escape")
	}

	next := index + 1
	switch line[next] {
	case 'n':
		return '\n', next, nil
	case 'r':
		return '\r', next, nil
	case 't':
		return '\t', next, nil
	case 'b':
		return '\b', next, nil
	case 'a':
		return '\a', next, nil
	case 'x':
		if next+2 >= len(line) {
			return 0, index, fmt.Errorf("protocol error: unfinished hexadecimal escape")
		}
		high, ok := hexValue(line[next+1])
		if !ok {
			return 0, index, fmt.Errorf("protocol error: invalid hexadecimal escape")
		}
		low, ok := hexValue(line[next+2])
		if !ok {
			return 0, index, fmt.Errorf("protocol error: invalid hexadecimal escape")
		}
		return high<<4 | low, next + 2, nil
	default:
		return line[next], next, nil
	}
}

func hexValue(ch byte) (byte, bool) {
	switch {
	case ch >= '0' && ch <= '9':
		return ch - '0', true
	case ch >= 'a' && ch <= 'f':
		return ch - 'a' + 10, true
	case ch >= 'A' && ch <= 'F':
		return ch - 'A' + 10, true
	default:
		return 0, false
	}
}

func (r *resp) readSimple(typ string) (value, error) {
	line, _, err := r.readLine()
	if err != nil {
		return value{}, err
	}
	return value{Typ: typ, Str: string(line)}, nil
}

func (r *resp) readInteger() (value, error) {
	line, _, err := r.readLine()
	if err != nil {
		return value{}, err
	}
	if !validSignedDigits(string(line)) {
		return value{}, fmt.Errorf("protocol error: invalid integer %q", line)
	}
	number, err := strconv.ParseInt(string(line), 10, 64)
	if err != nil {
		return value{}, fmt.Errorf("protocol error: invalid integer %q", line)
	}
	return value{Typ: "integer", Num: number}, nil
}

func (r *resp) readBoolean() (value, error) {
	line, _, err := r.readLine()
	if err != nil {
		return value{}, err
	}
	switch string(line) {
	case "t":
		return value{Typ: "boolean", Bool: true}, nil
	case "f":
		return value{Typ: "boolean"}, nil
	default:
		return value{}, fmt.Errorf("protocol error: invalid boolean %q", line)
	}
}

func (r *resp) readDouble() (value, error) {
	line, _, err := r.readLine()
	if err != nil {
		return value{}, err
	}
	number, err := parseDouble(string(line))
	if err != nil {
		return value{}, fmt.Errorf("protocol error: invalid double %q", line)
	}
	return value{Typ: "double", Float: number}, nil
}

func (r *resp) readBigNumber() (value, error) {
	line, _, err := r.readLine()
	if err != nil {
		return value{}, err
	}
	if !validBigNumber(string(line)) {
		return value{}, fmt.Errorf("protocol error: invalid big number %q", line)
	}
	return value{Typ: "big number", Str: string(line)}, nil
}

func (r *resp) readNull() (value, error) {
	line, _, err := r.readLine()
	if err != nil {
		return value{}, err
	}
	if len(line) != 0 {
		return value{}, fmt.Errorf("protocol error: invalid null")
	}
	return value{Typ: "null", NullKind: "resp3"}, nil
}

func (r *resp) readBulk() (value, error) {
	length, null, streamed, err := r.readLength(true, true)
	if err != nil {
		return value{}, err
	}
	if null {
		return value{Typ: "null", NullKind: "bulk"}, nil
	}
	if streamed {
		data, err := r.readStreamedString()
		if err != nil {
			return value{}, err
		}
		return value{Typ: "bulk", Bulk: data, Streamed: true}, nil
	}

	data, err := r.readString(length)
	if err != nil {
		return value{}, err
	}
	return value{Typ: "bulk", Bulk: data}, nil
}

func (r *resp) readBulkError() (value, error) {
	length, _, _, err := r.readLength(false, false)
	if err != nil {
		return value{}, err
	}
	data, err := r.readString(length)
	if err != nil {
		return value{}, err
	}
	return value{Typ: "bulk error", Bulk: data}, nil
}

func (r *resp) readVerbatim() (value, error) {
	length, _, _, err := r.readLength(false, false)
	if err != nil {
		return value{}, err
	}
	data, err := r.readString(length)
	if err != nil {
		return value{}, err
	}
	if len(data) < 4 || data[3] != ':' {
		return value{}, fmt.Errorf("protocol error: invalid verbatim string")
	}
	return value{Typ: "verbatim", Str: data[:3], Bulk: data[4:]}, nil
}

func (r *resp) readAggregate(typ string, allowStreamed, allowNull bool) (value, error) {
	length, null, streamed, err := r.readLength(allowNull, allowStreamed)
	if err != nil {
		return value{}, err
	}
	if null {
		return value{Typ: "null", NullKind: "array"}, nil
	}

	items := make([]value, 0)
	if streamed {
		for {
			next, err := r.reader.Peek(1)
			if err != nil {
				return value{}, err
			}
			if next[0] == TYPE_END {
				if _, err := r.reader.ReadByte(); err != nil {
					return value{}, err
				}
				line, _, err := r.readLine()
				if err != nil {
					return value{}, err
				}
				if len(line) != 0 {
					return value{}, fmt.Errorf("protocol error: invalid aggregate terminator")
				}
				break
			}

			item, err := r.read()
			if err != nil {
				return value{}, err
			}
			items = append(items, item)
		}
	} else {
		itemCount := length
		if typ == "map" {
			itemCount, err = pairItemCount(length)
			if err != nil {
				return value{}, err
			}
		}
		for i := uint64(0); i < itemCount; i++ {
			item, err := r.read()
			if err != nil {
				return value{}, err
			}
			items = append(items, item)
		}
	}

	if typ == "map" && len(items)%2 != 0 {
		return value{}, fmt.Errorf("protocol error: map has an odd number of elements")
	}
	if typ == "push" && (len(items) == 0 || !isStringValue(items[0])) {
		return value{}, fmt.Errorf("protocol error: push must start with a string")
	}
	return value{Typ: typ, Array: items, Streamed: streamed}, nil
}

func (r *resp) readAttributed() (value, error) {
	length, _, _, err := r.readLength(false, false)
	if err != nil {
		return value{}, err
	}
	itemCount, err := pairItemCount(length)
	if err != nil {
		return value{}, err
	}
	attributes := make([]value, 0)
	for i := uint64(0); i < itemCount; i++ {
		attribute, err := r.read()
		if err != nil {
			return value{}, err
		}
		attributes = append(attributes, attribute)
	}

	next, err := r.read()
	if err != nil {
		return value{}, err
	}
	next.Attributes = append(attributes, next.Attributes...)
	return next, nil
}

func pairItemCount(pairs uint64) (uint64, error) {
	if pairs > math.MaxUint64/2 {
		return 0, fmt.Errorf("protocol error: aggregate length is too large")
	}
	return pairs * 2, nil
}

func (r *resp) readStreamedString() (string, error) {
	var data strings.Builder
	for {
		typ, err := r.reader.ReadByte()
		if err != nil {
			return "", err
		}
		if typ != TYPE_CHUNK {
			return "", fmt.Errorf("protocol error: expected streamed string chunk")
		}

		line, _, err := r.readLine()
		if err != nil {
			return "", err
		}
		length, err := parseLength(line)
		if err != nil {
			return "", err
		}
		if length == 0 {
			return data.String(), nil
		}

		chunk, err := r.readString(length)
		if err != nil {
			return "", err
		}
		data.WriteString(chunk)
	}
}

func (r *resp) readLength(allowNull, allowStreamed bool) (uint64, bool, bool, error) {
	line, _, err := r.readLine()
	if err != nil {
		return 0, false, false, err
	}
	if allowNull && string(line) == "-1" {
		return 0, true, false, nil
	}
	if allowStreamed && string(line) == "?" {
		return 0, false, true, nil
	}

	length, err := parseLength(line)
	if err != nil {
		return 0, false, false, err
	}
	return length, false, false, nil
}

func (r *resp) readString(length uint64) (string, error) {
	if length > uint64(math.MaxInt64) {
		return "", fmt.Errorf("protocol error: string length is too large")
	}
	var data strings.Builder
	if _, err := io.CopyN(&data, r.reader, int64(length)); err != nil {
		return "", err
	}
	line, _, err := r.readLine()
	if err != nil {
		return "", err
	}
	if len(line) != 0 {
		return "", fmt.Errorf("protocol error: invalid string terminator")
	}
	return data.String(), nil
}

func (r *resp) readLine() ([]byte, int, error) {
	var nbyte int
	var line []byte
	for {
		b, err := r.reader.ReadByte()
		if err != nil {
			return nil, 0, err
		}
		nbyte++
		if b == '\n' {
			if len(line) == 0 || line[len(line)-1] != '\r' {
				return nil, nbyte, fmt.Errorf("protocol error: invalid line terminator")
			}
			return line[:len(line)-1], nbyte, nil
		}
		line = append(line, b)
	}
}

func parseLength(data []byte) (uint64, error) {
	if len(data) == 0 {
		return 0, fmt.Errorf("protocol error: empty length")
	}
	for _, b := range data {
		if b < '0' || b > '9' {
			return 0, fmt.Errorf("protocol error: invalid length %q", data)
		}
	}
	number, err := strconv.ParseUint(string(data), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("protocol error: invalid length %q", data)
	}
	return number, nil
}

func parseDouble(data string) (float64, error) {
	switch strings.ToLower(data) {
	case "inf", "+inf":
		return math.Inf(1), nil
	case "-inf":
		return math.Inf(-1), nil
	case "nan", "+nan", "-nan":
		return math.NaN(), nil
	}

	lower := strings.ToLower(data)
	if (strings.HasPrefix(lower, "nan(") || strings.HasPrefix(lower, "-nan(")) && strings.HasSuffix(lower, ")") {
		return math.NaN(), nil
	}
	if !validDoubleSyntax(data) {
		return 0, fmt.Errorf("invalid double")
	}
	return strconv.ParseFloat(data, 64)
}

func validDoubleSyntax(data string) bool {
	if data == "" {
		return false
	}
	if data[0] == '+' || data[0] == '-' {
		data = data[1:]
	}

	digits := 0
	for len(data) > 0 && data[0] >= '0' && data[0] <= '9' {
		digits++
		data = data[1:]
	}
	if digits == 0 {
		return false
	}

	if strings.HasPrefix(data, ".") {
		data = data[1:]
		digits = 0
		for len(data) > 0 && data[0] >= '0' && data[0] <= '9' {
			digits++
			data = data[1:]
		}
		if digits == 0 {
			return false
		}
	}

	if len(data) > 0 && (data[0] == 'e' || data[0] == 'E') {
		data = data[1:]
		if len(data) > 0 && (data[0] == '+' || data[0] == '-') {
			data = data[1:]
		}
		digits = 0
		for len(data) > 0 && data[0] >= '0' && data[0] <= '9' {
			digits++
			data = data[1:]
		}
		if digits == 0 {
			return false
		}
	}

	return data == ""
}

func validSignedDigits(data string) bool {
	if data == "" {
		return false
	}
	if data[0] == '+' || data[0] == '-' {
		data = data[1:]
	}
	if data == "" {
		return false
	}
	for _, b := range []byte(data) {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

func validBigNumber(data string) bool {
	return validSignedDigits(data)
}

func (v value) marshal() ([]byte, error) {
	var data []byte
	if len(v.Attributes) > 0 {
		attributes, err := v.marshalMap(TYPE_ATTRIBUTE, v.Attributes, false)
		if err != nil {
			return nil, err
		}
		data = append(data, attributes...)
	}

	core, err := v.marshalCore()
	if err != nil {
		return nil, err
	}
	return append(data, core...), nil
}

func (v value) marshalCore() ([]byte, error) {
	switch v.Typ {
	case "string":
		return marshalLine(TYPE_STRING, v.Str)
	case "error":
		return marshalLine(TYPE_ERROR, v.Str)
	case "integer":
		return []byte(fmt.Sprintf(":%d\r\n", v.Num)), nil
	case "bulk":
		return v.marshalString(TYPE_BULK, v.Bulk, v.Streamed)
	case "array":
		return v.marshalAggregate(TYPE_ARRAY)
	case "null":
		return marshalNull(v.NullKind)
	case "boolean":
		if v.Bool {
			return []byte("#t\r\n"), nil
		}
		return []byte("#f\r\n"), nil
	case "double":
		return []byte(fmt.Sprintf(",%s\r\n", formatDouble(v.Float))), nil
	case "big number":
		if !validBigNumber(v.Str) {
			return nil, fmt.Errorf("invalid big number %q", v.Str)
		}
		return marshalLine(TYPE_BIG_NUMBER, v.Str)
	case "bulk error":
		if v.Streamed {
			return nil, fmt.Errorf("streamed bulk errors are not supported")
		}
		return v.marshalString(TYPE_BULK_ERROR, v.Bulk, false)
	case "verbatim":
		if v.Streamed {
			return nil, fmt.Errorf("streamed verbatim strings are not supported")
		}
		if len(v.Str) != 3 {
			return nil, fmt.Errorf("verbatim encoding must be exactly three bytes")
		}
		return v.marshalString(TYPE_VERBATIM, v.Str+":"+v.Bulk, false)
	case "map":
		return v.marshalAggregate(TYPE_MAP)
	case "set":
		return v.marshalAggregate(TYPE_SET)
	case "push":
		if v.Streamed {
			return nil, fmt.Errorf("streamed pushes are not supported")
		}
		return v.marshalAggregate(TYPE_PUSH)
	default:
		return nil, fmt.Errorf("unknown RESP value type %q", v.Typ)
	}
}

func (v value) marshalString(typ byte, data string, streamed bool) ([]byte, error) {
	if !streamed {
		encoded := []byte{typ}
		encoded = strconv.AppendInt(encoded, int64(len(data)), 10)
		encoded = append(encoded, '\r', '\n')
		encoded = append(encoded, data...)
		encoded = append(encoded, '\r', '\n')
		return encoded, nil
	}

	encoded := []byte{typ, '?', '\r', '\n'}
	for len(data) > 0 {
		chunkLength := min(len(data), 7)
		encoded = append(encoded, TYPE_CHUNK)
		encoded = strconv.AppendInt(encoded, int64(chunkLength), 10)
		encoded = append(encoded, '\r', '\n')
		encoded = append(encoded, data[:chunkLength]...)
		encoded = append(encoded, '\r', '\n')
		data = data[chunkLength:]
	}
	return append(encoded, TYPE_CHUNK, '0', '\r', '\n'), nil
}

func (v value) marshalAggregate(typ byte) ([]byte, error) {
	if typ == TYPE_MAP {
		if len(v.Array)%2 != 0 {
			return nil, fmt.Errorf("map has an odd number of elements")
		}
		return v.marshalMap(typ, v.Array, v.Streamed)
	}

	count := len(v.Array)
	if typ == TYPE_PUSH && count == 0 {
		return nil, fmt.Errorf("push must contain a type element")
	}
	encoded := []byte{typ}
	if v.Streamed {
		encoded = append(encoded, '?', '\r', '\n')
	} else {
		encoded = strconv.AppendInt(encoded, int64(count), 10)
		encoded = append(encoded, '\r', '\n')
	}
	for _, item := range v.Array {
		child, err := item.marshal()
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, child...)
	}
	if v.Streamed {
		encoded = append(encoded, TYPE_END, '\r', '\n')
	}
	return encoded, nil
}

func (v value) marshalMap(typ byte, items []value, streamed bool) ([]byte, error) {
	if len(items)%2 != 0 {
		return nil, fmt.Errorf("map has an odd number of elements")
	}
	encoded := []byte{typ}
	if streamed {
		encoded = append(encoded, '?', '\r', '\n')
	} else {
		encoded = strconv.AppendInt(encoded, int64(len(items)/2), 10)
		encoded = append(encoded, '\r', '\n')
	}
	for _, item := range items {
		child, err := item.marshal()
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, child...)
	}
	if streamed {
		encoded = append(encoded, TYPE_END, '\r', '\n')
	}
	return encoded, nil
}

func marshalLine(typ byte, data string) ([]byte, error) {
	if strings.ContainsAny(data, "\r\n") {
		return nil, fmt.Errorf("simple RESP values cannot contain CR or LF")
	}
	return []byte(fmt.Sprintf("%c%s\r\n", typ, data)), nil
}

func marshalNull(kind string) ([]byte, error) {
	switch kind {
	case "", "bulk":
		return []byte("$-1\r\n"), nil
	case "resp3":
		return []byte("_\r\n"), nil
	case "array":
		return []byte("*-1\r\n"), nil
	default:
		return nil, fmt.Errorf("unknown null kind %q", kind)
	}
}

func isStringValue(v value) bool {
	switch v.Typ {
	case "string", "bulk", "verbatim":
		return true
	default:
		return false
	}
}

func formatDouble(number float64) string {
	switch {
	case math.IsInf(number, 1):
		return "inf"
	case math.IsInf(number, -1):
		return "-inf"
	case math.IsNaN(number):
		return "nan"
	default:
		return strconv.FormatFloat(number, 'g', -1, 64)
	}
}
