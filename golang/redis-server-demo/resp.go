package main

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
)

const (
	TYPE_STRING  = '+'
	TYPE_ERROR   = '-'
	TYPE_INTEGER = ':'
	TYPE_BULK    = '$'
	TYPE_ARRAY   = '*'
)

// RESP spec
// https://redis.io/docs/latest/develop/reference/protocol-spec/
// The first byte in an RESP-serialized payload always identifies its type. Subsequent bytes constitute the type's contents.

// deserilize RESP request message(binary) into value data structure
type value struct {
	Typ   string  `json:"type,omitempty"`
	Str   string  `json:"string,omitempty"`
	Num   int     `json:"number,omitempty"`
	Bulk  string  `json:"bulk,omitempty"`
	Array []value `json:"array,omitempty"`
}

type resp struct {
	reader *bufio.Reader
}

type respWriter struct {
	writer io.Writer
}

func newResp(reader io.Reader) *resp {
	return &resp{
		reader: bufio.NewReader(reader),
	}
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

	fmt.Printf("_type: %v -> %q\n", string(typ), typ)

	switch typ {
	case TYPE_ARRAY:
		return r.readArray()
	case TYPE_BULK:
		return r.readBulk()
	default:
		return value{}, fmt.Errorf("unknown RESP type %q", typ)
	}
}

// format: *<number-of-elements>\r\n<element-1>...<element-n>
//
// e.g. *3\r\n$3\r\nset\r\n$3\r\nkey\r\n$5\r\nvalue\r\n
// len = 3
// element[0] = set
// element[1] = key
// element[2] = value
func (r *resp) readArray() (value, error) {
	v := value{}
	v.Typ = "array"

	len, _, err := r.readInteger()
	if err != nil {
		return v, err
	}
	if len < 0 {
		return v, fmt.Errorf("invalid array length %d", len)
	}

	v.Array = make([]value, 0)
	for i := 0; i < len; i++ {
		val, err := r.read() // recursive call
		if err != nil {
			return v, err
		}

		v.Array = append(v.Array, val)
	}

	return v, nil
}

func (v value) marshal() ([]byte, error) {
	switch v.Typ {
	case "string":
		return []byte(fmt.Sprintf("+%s\r\n", v.Str)), nil
	case "error":
		return []byte(fmt.Sprintf("-%s\r\n", v.Str)), nil
	case "integer":
		return []byte(fmt.Sprintf(":%d\r\n", v.Num)), nil
	case "bulk":
		return v.marshalBulk()
	case "array":
		return v.marshalArray()
	case "null":
		return []byte("$-1\r\n"), nil
	default:
		return nil, fmt.Errorf("unknown RESP value type %q", v.Typ)
	}
}

func (v value) marshalBulk() ([]byte, error) {
	data := []byte{TYPE_BULK}
	data = strconv.AppendInt(data, int64(len(v.Bulk)), 10)
	data = append(data, '\r', '\n')
	data = append(data, v.Bulk...)
	data = append(data, '\r', '\n')
	return data, nil
}

func (v value) marshalArray() ([]byte, error) {
	data := []byte{TYPE_ARRAY}
	data = strconv.AppendInt(data, int64(len(v.Array)), 10)
	data = append(data, '\r', '\n')

	for _, item := range v.Array {
		child, err := item.marshal()
		if err != nil {
			return nil, err
		}
		data = append(data, child...)
	}
	return data, nil
}

func (r *resp) readLine() ([]byte, int, error) {
	var nbyte int
	var line []byte

	for {
		b, err := r.reader.ReadByte()
		if err != nil {
			return nil, 0, err
		}
		nbyte += 1
		if b == '\n' {
			if len(line) == 0 || line[len(line)-1] != '\r' {
				return nil, nbyte, fmt.Errorf("invalid RESP line ending")
			}
			return line[:len(line)-1], nbyte, nil
		}
		line = append(line, b)
	}
}

func (r *resp) readInteger() (int, int, error) {
	line, n, err := r.readLine() // content/data between \r\n
	if err != nil {
		return 0, 0, err
	}

	num, err := strconv.Atoi(string(line))
	if err != nil {
		return 0, n, err
	}
	return int(num), n, nil
}

// format: $<length>\r\n<data>\r\n
//
// e.g. $5\r\nvalue\r\n
// len  = 5
// bulk = value
func (r *resp) readBulk() (value, error) {
	v := value{}
	v.Typ = "bulk"

	bulkLen, _, err := r.readInteger()
	if err != nil {
		return v, err
	}
	if bulkLen < 0 {
		return v, fmt.Errorf("invalid bulk string length %d", bulkLen)
	}

	bulk := make([]byte, bulkLen)
	if _, err := io.ReadFull(r.reader, bulk); err != nil {
		return v, err
	}
	v.Bulk = string(bulk)

	ending, _, err := r.readLine()
	if err != nil {
		return v, err
	}
	if len(ending) != 0 {
		return v, fmt.Errorf("invalid bulk string ending")
	}

	return v, nil
}
