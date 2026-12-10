package dev.example.redis;

import static dev.example.redis.RespValue.AggregateKind.ARRAY;
import static dev.example.redis.RespValue.AggregateKind.MAP;
import static dev.example.redis.RespValue.AggregateKind.PUSH;
import static dev.example.redis.RespValue.AggregateKind.SET;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.List;
import org.junit.jupiter.api.Test;

class RespCodecTest {
    @Test
    void decodesBulkString() throws Exception {
        RespValue value = RespCodec.decode("$5\r\nhello\r\n");

        assertEquals(RespValue.bulk("hello"), value);
    }

    @Test
    void roundTripsEveryRespType() throws Exception {
        List<RespValue> values = List.of(
                RespValue.simple("OK"),
                RespValue.error("ERR unknown command"),
                RespValue.integer(Long.MIN_VALUE),
                RespValue.integer(Long.MAX_VALUE),
                RespValue.bulk("a\u0000b\r\nc"),
                new RespValue(new RespValue.NullValue(RespValue.NullKind.BULK)),
                new RespValue(new RespValue.NullValue(RespValue.NullKind.ARRAY)),
                new RespValue(new RespValue.NullValue(RespValue.NullKind.RESP3)),
                new RespValue(new RespValue.BooleanValue(true)),
                new RespValue(new RespValue.BooleanValue(false)),
                new RespValue(new RespValue.DoubleValue(1.25)),
                new RespValue(new RespValue.DoubleValue(Double.POSITIVE_INFINITY)),
                new RespValue(new RespValue.DoubleValue(Double.NEGATIVE_INFINITY)),
                new RespValue(new RespValue.DoubleValue(Double.NaN)),
                new RespValue(new RespValue.BigNumber("-3492890328409238509324850943850943825024385")),
                new RespValue(new RespValue.BulkError("SYNTAX invalid\r\nsyntax")),
                new RespValue(new RespValue.Verbatim("mkd", "# title\r\nbody")),
                new RespValue(new RespValue.Aggregate(MAP, List.of(
                        RespValue.simple("first"),
                        RespValue.integer(1),
                        RespValue.bulk("second"),
                        new RespValue(new RespValue.BooleanValue(true))), false)),
                new RespValue(new RespValue.Aggregate(SET, List.of(
                        RespValue.bulk("orange"),
                        RespValue.integer(100)), false)),
                new RespValue(new RespValue.Aggregate(PUSH, List.of(
                        RespValue.bulk("message"),
                        RespValue.bulk("channel"),
                        RespValue.bulk("payload")), false)),
                new RespValue(
                        List.of(RespValue.simple("ttl"), RespValue.integer(3600)),
                        new RespValue.Simple("OK")),
                new RespValue(new RespValue.Bulk("Hello world", true)),
                new RespValue(new RespValue.Aggregate(
                        ARRAY, List.of(RespValue.integer(1), RespValue.integer(2)), true)),
                new RespValue(new RespValue.Aggregate(
                        SET, List.of(RespValue.bulk("a")), true)),
                new RespValue(new RespValue.Aggregate(
                        MAP, List.of(RespValue.bulk("a"), RespValue.integer(1)), true)));

        for (RespValue value : values) {
            byte[] encoded = RespCodec.encode(value);
            RespValue decoded = new RespCodec(new ByteArrayInputStream(encoded)).read();
            assertEquals(value, decoded, value.body().getClass().getSimpleName());
        }
    }

    @Test
    void emitsCanonicalRespSpecExamples() throws Exception {
        assertEquals("+OK\r\n", encodeText(RespValue.simple("OK")));
        assertEquals(":-42\r\n", encodeText(RespValue.integer(-42)));
        assertEquals("$5\r\nhello\r\n", encodeText(RespValue.bulk("hello")));
        assertEquals("$-1\r\n", encodeText(RespValue.nullValue()));
        assertEquals("#t\r\n", encodeText(new RespValue(new RespValue.BooleanValue(true))));
        assertEquals(
                "*2\r\n$3\r\nkey\r\n$5\r\nvalue\r\n",
                encodeText(RespValue.array(List.of(
                        RespValue.bulk("key"), RespValue.bulk("value")))));
    }

    @Test
    void attributesAttachToTheFollowingValue() throws Exception {
        String wire = "*2\r\n:1\r\n|1\r\n+ttl\r\n:3600\r\n:3\r\n";

        RespValue decoded = RespCodec.decode(wire);

        assertEquals(wire, encodeText(decoded));
        assertEquals(2, ((RespValue.Aggregate) decoded.body()).items().get(1).attributes().size());
    }

    @Test
    void rejectsStreamedPushEncoding() {
        RespValue push = new RespValue(new RespValue.Aggregate(
                PUSH,
                List.of(RespValue.bulk("message")),
                true));

        assertThrows(IOException.class, () -> RespCodec.encode(push));
    }

    @Test
    void parsesQuotedInlineCommandsAndPipelines() throws Exception {
        RespCodec codec = new RespCodec(new ByteArrayInputStream((
                "SET \"hello world\" 'a b'\\x21\r\n"
                        + "PING\r\n"
                        + "*1\r\n$4\r\nPING\r\n").getBytes(StandardCharsets.ISO_8859_1)));

        RespValue set = codec.readRequest();
        RespValue inlinePing = codec.readRequest();
        RespValue framedPing = codec.readRequest();

        assertEquals(List.of(
                RespValue.bulk("SET"),
                RespValue.bulk("hello world"),
                RespValue.bulk("a b!")), ((RespValue.Aggregate) set.body()).items());
        assertEquals(RespValue.bulk("PING"), ((RespValue.Aggregate) inlinePing.body()).items().get(0));
        assertEquals(RespValue.bulk("PING"), ((RespValue.Aggregate) framedPing.body()).items().get(0));
    }

    @Test
    void rejectsMalformedInput() {
        List<String> malformed = List.of(
                "?\r\n",
                ":not-a-number\r\n",
                "#x\r\n",
                ",not-a-number\r\n",
                ",.5\r\n",
                ",1.\r\n",
                ",1e\r\n",
                ",1e309\r\n",
                ",1e-4000\r\n",
                ",0x1p2\r\n",
                "(12.3\r\n",
                "(+\r\n",
                "_x\r\n",
                "$3\r\nab\r\n",
                "=3\r\ntxt\r\n",
                "%1\r\n+key\r\n",
                "%18446744073709551615\r\n",
                "*?\r\n:1\r\n",
                ">0\r\n",
                ">1\r\n:1\r\n",
                "+bad\n");

        for (String wire : malformed) {
            assertThrows(IOException.class, () -> RespCodec.decode(wire), wire);
        }
    }

    @Test
    void preservesEveryByteInBulkStrings() throws Exception {
        byte[] payload = new byte[256];
        for (int index = 0; index < payload.length; index++) {
            payload[index] = (byte) index;
        }
        RespValue value = RespValue.bulk(new String(payload, StandardCharsets.ISO_8859_1));

        byte[] encoded = RespCodec.encode(value);
        RespValue decoded = new RespCodec(new ByteArrayInputStream(encoded)).read();
        String data = ((RespValue.Bulk) decoded.body()).data();

        assertEquals(new String(payload, StandardCharsets.ISO_8859_1), data);
    }

    private static String encodeText(RespValue value) throws IOException {
        return new String(RespCodec.encode(value), StandardCharsets.ISO_8859_1);
    }
}
