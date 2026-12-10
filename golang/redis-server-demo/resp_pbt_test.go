package main

import (
	"bytes"
	"math"
	"math/rand"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/quick"
)

func (value) Generate(random *rand.Rand, size int) reflect.Value {
	return reflect.ValueOf(generateRESPValue(random, size, 0))
}

func TestRESPRoundTripPBT(t *testing.T) {
	config := &quick.Config{
		MaxCount: 1000,
		Rand:     rand.New(rand.NewSource(1)),
	}
	requireProperty(t, quick.Check(func(input value) bool {
		encoded, err := marshalValue(input)
		if err != nil {
			return false
		}
		decoded, err := newResp(bytes.NewReader(encoded)).read()
		if err != nil {
			return false
		}
		reencoded, err := marshalValue(decoded)
		return err == nil && bytes.Equal(encoded, reencoded)
	}, config))
}

func TestRESPPipelinePBT(t *testing.T) {
	config := &quick.Config{
		MaxCount: 500,
		Rand:     rand.New(rand.NewSource(2)),
	}
	requireProperty(t, quick.Check(func(first, second value) bool {
		firstWire, err := marshalValue(first)
		if err != nil {
			return false
		}
		secondWire, err := marshalValue(second)
		if err != nil {
			return false
		}

		reader := newResp(bytes.NewReader(append(firstWire, secondWire...)))
		decodedFirst, err := reader.read()
		if err != nil {
			return false
		}
		decodedSecond, err := reader.read()
		if err != nil {
			return false
		}

		reencodedFirst, err := marshalValue(decodedFirst)
		if err != nil {
			return false
		}
		reencodedSecond, err := marshalValue(decodedSecond)
		return err == nil &&
			bytes.Equal(firstWire, reencodedFirst) &&
			bytes.Equal(secondWire, reencodedSecond)
	}, config))
}

func TestRESPTruncatedWirePBT(t *testing.T) {
	config := &quick.Config{
		MaxCount: 300,
		Rand:     rand.New(rand.NewSource(3)),
	}
	requireProperty(t, quick.Check(func(input value) bool {
		encoded, err := marshalValue(input)
		if err != nil {
			return false
		}
		for length := 0; length < len(encoded); length++ {
			if _, err := newResp(bytes.NewReader(encoded[:length])).read(); err == nil {
				return false
			}
		}
		return true
	}, config))
}

func FuzzRESPDecoder(f *testing.F) {
	for _, seed := range []string{
		"+OK\r\n",
		"*2\r\n$3\r\nSET\r\n$5\r\nvalue\r\n",
		"|1\r\n+ttl\r\n:1\r\n#t\r\n",
		"$?\r\n;3\r\nabc\r\n;0\r\n",
		"%?\r\n+a\r\n:1\r\n.\r\n",
		"~2\r\n:1\r\n:2\r\n",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		reader := newResp(bytes.NewReader(data))
		for i := 0; i < 100; i++ {
			if _, err := reader.read(); err != nil {
				return
			}
		}
	})
}

func FuzzRESPInlineCommand(f *testing.F) {
	for _, seed := range []string{
		"PING\r\n",
		"SET key value\r\n",
		"SET \"hello world\" a\\x21\r\n",
		"  PING\t\r\n",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, command string) {
		args, err := splitInlineCommand(strings.TrimSuffix(command, "\r\n"))
		if err != nil {
			return
		}
		for _, arg := range args {
			_ = len(arg)
		}
	})
}

func requireProperty(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func generateRESPValue(random *rand.Rand, size, depth int) value {
	scalarTypes := 10
	typ := random.Intn(scalarTypes)
	if depth < 4 {
		typ = random.Intn(scalarTypes + 4)
	}

	var result value
	switch typ {
	case 0:
		result = value{Typ: "string", Str: randomRESPBytes(random, size, true)}
	case 1:
		result = value{Typ: "error", Str: randomRESPBytes(random, size, true)}
	case 2:
		result = value{Typ: "integer", Num: int64(random.Uint64())}
	case 3:
		result = value{Typ: "bulk", Bulk: randomRESPBytes(random, size, false), Streamed: random.Intn(2) == 0}
	case 4:
		kinds := []string{"bulk", "array", "resp3"}
		result = value{Typ: "null", NullKind: kinds[random.Intn(len(kinds))]}
	case 5:
		result = value{Typ: "boolean", Bool: random.Intn(2) == 0}
	case 6:
		number := math.Float64frombits(random.Uint64())
		for math.IsNaN(number) {
			number = random.Float64()
		}
		if random.Intn(20) == 0 {
			number = math.Inf(random.Intn(2)*2 - 1)
		}
		result = value{Typ: "double", Float: number}
	case 7:
		result = value{Typ: "big number", Str: randomBigNumber(random, size)}
	case 8:
		result = value{Typ: "bulk error", Bulk: randomRESPBytes(random, size, false)}
	case 9:
		encodings := []string{"txt", "mkd"}
		result = value{Typ: "verbatim", Str: encodings[random.Intn(len(encodings))], Bulk: randomRESPBytes(random, size, false)}
	case 10:
		result = value{Typ: "array", Array: generateRESPItems(random, size, depth+1), Streamed: random.Intn(2) == 0}
	case 11:
		result = value{Typ: "map", Array: generateRESPEvenItems(random, size, depth+1), Streamed: random.Intn(2) == 0}
	case 12:
		result = value{Typ: "set", Array: generateRESPItems(random, size, depth+1), Streamed: random.Intn(2) == 0}
	case 13:
		result = value{Typ: "push", Array: generateRESPPush(random, size, depth+1)}
	}

	if depth < 4 && random.Intn(3) == 0 {
		result.Attributes = generateRESPEvenItems(random, size, depth+1)
	}
	return result
}

func generateRESPItems(random *rand.Rand, size, depth int) []value {
	count := random.Intn(min(max(size, 0), 4))
	items := make([]value, 0, count)
	for i := 0; i < count; i++ {
		items = append(items, generateRESPValue(random, size, depth))
	}
	return items
}

func generateRESPEvenItems(random *rand.Rand, size, depth int) []value {
	items := generateRESPItems(random, size, depth)
	if len(items)%2 != 0 {
		items = items[:len(items)-1]
	}
	return items
}

func generateRESPPush(random *rand.Rand, size, depth int) []value {
	first := generateRESPValue(random, size, depth)
	switch first.Typ {
	case "string", "bulk", "verbatim":
	default:
		first = value{Typ: "bulk", Bulk: randomRESPBytes(random, size, false)}
	}

	items := []value{first}
	items = append(items, generateRESPItems(random, size, depth)...)
	return items
}

func randomRESPBytes(random *rand.Rand, size int, simple bool) string {
	length := random.Intn(min(max(size, 0), 32))
	data := make([]byte, length)
	for i := range data {
		for {
			data[i] = byte(random.Intn(256))
			if !simple || (data[i] != '\r' && data[i] != '\n') {
				break
			}
		}
	}
	return string(data)
}

func randomBigNumber(random *rand.Rand, size int) string {
	length := random.Intn(min(max(size, 0), 48)) + 1
	var number strings.Builder
	if random.Intn(3) == 0 {
		number.WriteByte('-')
	}
	digits := strconv.Itoa(random.Intn(10))
	for len(digits) < length {
		digits += strconv.Itoa(random.Intn(10))
	}
	number.WriteString(digits)
	return number.String()
}
