package main

import (
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRESPSpecRoundTrip(t *testing.T) {
	values := []value{
		{Typ: "string", Str: "OK"},
		{Typ: "error", Str: "ERR unknown command"},
		{Typ: "integer", Num: math.MinInt64},
		{Typ: "integer", Num: math.MaxInt64},
		{Typ: "bulk", Bulk: "a\x00b\r\nc"},
		{Typ: "null", NullKind: "bulk"},
		{Typ: "null", NullKind: "array"},
		{Typ: "null", NullKind: "resp3"},
		{Typ: "boolean", Bool: true},
		{Typ: "boolean", Bool: false},
		{Typ: "double", Float: 1.25},
		{Typ: "double", Float: math.Inf(1)},
		{Typ: "double", Float: math.Inf(-1)},
		{Typ: "double", Float: math.NaN()},
		{Typ: "big number", Str: "-3492890328409238509324850943850943825024385"},
		{Typ: "bulk error", Bulk: "SYNTAX invalid\r\nsyntax"},
		{Typ: "verbatim", Str: "mkd", Bulk: "# title\r\nbody"},
		{Typ: "map", Array: []value{
			{Typ: "string", Str: "first"},
			{Typ: "integer", Num: 1},
			{Typ: "bulk", Bulk: "second"},
			{Typ: "boolean", Bool: true},
		}},
		{Typ: "set", Array: []value{
			{Typ: "bulk", Bulk: "orange"},
			{Typ: "integer", Num: 100},
		}},
		{Typ: "push", Array: []value{
			{Typ: "bulk", Bulk: "message"},
			{Typ: "bulk", Bulk: "channel"},
			{Typ: "bulk", Bulk: "payload"},
		}},
		{
			Typ: "string",
			Str: "OK",
			Attributes: []value{
				{Typ: "string", Str: "ttl"},
				{Typ: "integer", Num: 3600},
			},
		},
		{Typ: "bulk", Bulk: "Hello world", Streamed: true},
		{Typ: "array", Streamed: true, Array: []value{
			{Typ: "integer", Num: 1},
			{Typ: "integer", Num: 2},
		}},
		{Typ: "set", Streamed: true, Array: []value{
			{Typ: "bulk", Bulk: "a"},
		}},
		{Typ: "map", Streamed: true, Array: []value{
			{Typ: "bulk", Bulk: "a"},
			{Typ: "integer", Num: 1},
		}},
	}

	for _, input := range values {
		encoded, err := marshalValue(input)
		require.NoError(t, err, input.Typ)

		decoded, err := newResp(strings.NewReader(string(encoded))).read()
		require.NoError(t, err, input.Typ)

		reencoded, err := marshalValue(decoded)
		require.NoError(t, err, input.Typ)
		assert.Equal(t, string(encoded), string(reencoded), input.Typ)
	}
}

func TestRESPSpecExamples(t *testing.T) {
	tests := []struct {
		wire      string
		canonical string
		value     value
	}{
		{wire: "+OK\r\n", value: value{Typ: "string", Str: "OK"}},
		{wire: "-ERR failed\r\n", value: value{Typ: "error", Str: "ERR failed"}},
		{wire: ":-42\r\n", value: value{Typ: "integer", Num: -42}},
		{wire: "$5\r\nhello\r\n", value: value{Typ: "bulk", Bulk: "hello"}},
		{wire: "$-1\r\n", value: value{Typ: "null", NullKind: "bulk"}},
		{wire: "*-1\r\n", value: value{Typ: "null", NullKind: "array"}},
		{wire: "_\r\n", value: value{Typ: "null", NullKind: "resp3"}},
		{wire: "#t\r\n", value: value{Typ: "boolean", Bool: true}},
		{wire: ",1.23\r\n", value: value{Typ: "double", Float: 1.23}},
		{wire: "(123456789012345678901234567890\r\n", value: value{Typ: "big number", Str: "123456789012345678901234567890"}},
		{wire: "!6\r\nSYNTAX\r\n", value: value{Typ: "bulk error", Bulk: "SYNTAX"}},
		{wire: "=15\r\ntxt:Some string\r\n", value: value{Typ: "verbatim", Str: "txt", Bulk: "Some string"}},
		{wire: "~2\r\n+a\r\n:1\r\n", value: value{Typ: "set", Array: []value{{Typ: "string", Str: "a"}, {Typ: "integer", Num: 1}}}},
		{wire: ">2\r\n+message\r\n+hello\r\n", value: value{Typ: "push", Array: []value{{Typ: "string", Str: "message"}, {Typ: "string", Str: "hello"}}}},
		{
			wire:      "$?\r\n;5\r\nHello\r\n;6\r\n world\r\n;0\r\n",
			canonical: "$?\r\n;7\r\nHello w\r\n;4\r\norld\r\n;0\r\n",
			value:     value{Typ: "bulk", Bulk: "Hello world", Streamed: true},
		},
		{wire: "*?\r\n:1\r\n:2\r\n.\r\n", value: value{Typ: "array", Streamed: true, Array: []value{{Typ: "integer", Num: 1}, {Typ: "integer", Num: 2}}}},
	}

	for _, tt := range tests {
		t.Run(tt.wire, func(t *testing.T) {
			decoded, err := newResp(strings.NewReader(tt.wire)).read()
			require.NoError(t, err)
			encoded, err := marshalValue(decoded)
			require.NoError(t, err)
			canonical := tt.canonical
			if canonical == "" {
				canonical = tt.wire
			}
			assert.Equal(t, canonical, string(encoded))
		})
	}
}

func TestRESPAttributesAttachToFollowingValue(t *testing.T) {
	wire := "*2\r\n:1\r\n|1\r\n+ttl\r\n:3600\r\n:3\r\n"
	decoded, err := newResp(strings.NewReader(wire)).read()
	require.NoError(t, err)
	require.Len(t, decoded.Array, 2)
	assert.Len(t, decoded.Array[1].Attributes, 2)

	encoded, err := marshalValue(decoded)
	require.NoError(t, err)
	assert.Equal(t, wire, string(encoded))
}

func TestRESPInlineCommands(t *testing.T) {
	r := newResp(strings.NewReader("SET \"hello world\" 'a b'\\x21\r\n"))

	request, err := r.readRequest()
	require.NoError(t, err)
	assert.Equal(t, []value{
		{Typ: "bulk", Bulk: "SET"},
		{Typ: "bulk", Bulk: "hello world"},
		{Typ: "bulk", Bulk: "a b!"},
	}, request.Array)
}

func TestRESPInlineAndMultibulkPipeline(t *testing.T) {
	r := newResp(strings.NewReader("PING\r\n*1\r\n$4\r\nPING\r\n"))

	first, err := r.readRequest()
	require.NoError(t, err)
	assert.Equal(t, "PING", first.Array[0].Bulk)

	second, err := r.readRequest()
	require.NoError(t, err)
	assert.Equal(t, "PING", second.Array[0].Bulk)
}

func TestRESPInlineCommandErrors(t *testing.T) {
	for _, input := range []string{"SET \"unterminated\r\n", "PING \\x0\r\n"} {
		_, err := newResp(strings.NewReader(input)).readRequest()
		require.Error(t, err)
	}
}

func TestRESPMalformedInput(t *testing.T) {
	tests := []string{
		"?\r\n",
		":not-a-number\r\n",
		"#x\r\n",
		",not-a-number\r\n",
		",.5\r\n",
		",1.\r\n",
		",1e\r\n",
		",0x1p2\r\n",
		"(12.3\r\n",
		"(+\r\n",
		"_x\r\n",
		"$3\r\nab\r\n",
		"=3\r\ntxt\r\n",
		"%1\r\n+key\r\n",
		"%18446744073709551615\r\n",
		"|18446744073709551615\r\n",
		"%?\r\n+a\r\n:1\r\n+b\r\n.\r\n",
		"*?\r\n:1\r\n",
		">0\r\n",
		">1\r\n:1\r\n",
		"+bad\n",
	}

	for _, wire := range tests {
		t.Run(strings.ReplaceAll(wire, "\r\n", " "), func(t *testing.T) {
			_, err := newResp(strings.NewReader(wire)).read()
			require.Error(t, err)
		})
	}
}
