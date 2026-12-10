package dev.example.redis;

import static dev.example.redis.RespValue.AggregateKind.MAP;
import static dev.example.redis.RespValue.AggregateKind.PUSH;
import static dev.example.redis.RespValue.AggregateKind.SET;
import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.stream.Collectors;
import net.jqwik.api.Arbitraries;
import net.jqwik.api.Arbitrary;
import net.jqwik.api.Combinators;
import net.jqwik.api.ForAll;
import net.jqwik.api.Property;
import net.jqwik.api.Provide;

class RespPropertyTest {
    @Property(tries = 500)
    void arbitraryValuesRoundTripThroughRESP(
            @ForAll("respValues") RespValue original
    ) throws IOException {
        byte[] encoded = RespCodec.encode(original);
        RespValue decoded = new RespCodec(new ByteArrayInputStream(encoded)).read();

        assertEquals(original, decoded);
        assertArrayEquals(encoded, RespCodec.encode(decoded));
    }

    @Property(tries = 300)
    void escapedInlineArgumentsRoundTrip(
            @ForAll("arguments") List<String> arguments
    ) throws IOException {
        String wire = arguments.stream()
                .map(RespPropertyTest::escapeEachByte)
                .collect(Collectors.joining(" ")) + "\r\n";

        RespValue request = new RespCodec(new ByteArrayInputStream(
                wire.getBytes(StandardCharsets.ISO_8859_1))).readRequest();

        assertEquals(
                arguments.stream().map(RespValue::bulk).toList(),
                ((RespValue.Aggregate) request.body()).items());
    }

    @Provide
    Arbitrary<RespValue> respValues() {
        Arbitrary<String> bytes = Arbitraries.strings()
                .withCharRange('\u0000', '\u00ff')
                .ofMaxLength(80);
        Arbitrary<String> lineSafe = Arbitraries.strings()
                .withCharRange('\u0000', '\u00ff')
                .excludeChars('\r', '\n')
                .ofMaxLength(80);
        Arbitrary<Boolean> booleans = Arbitraries.of(true, false);

        Arbitrary<RespValue.Body> leaves = Arbitraries.oneOf(
                lineSafe.map(RespValue.Simple::new),
                lineSafe.map(RespValue.Error::new),
                Arbitraries.longs().map(RespValue.IntegerValue::new),
                Combinators.combine(bytes, booleans).as(RespValue.Bulk::new),
                Arbitraries.of(RespValue.NullKind.class)
                        .map(RespValue.NullValue::new),
                booleans.map(RespValue.BooleanValue::new),
                Arbitraries.doubles()
                        .filter(Double::isFinite)
                        .map(RespValue.DoubleValue::new),
                Combinators.combine(
                                Arbitraries.of("", "+", "-"),
                                Arbitraries.strings().numeric().ofMinLength(1).ofMaxLength(30))
                        .as((sign, digits) -> new RespValue.BigNumber(sign + digits)),
                bytes.map(RespValue.BulkError::new),
                Combinators.combine(
                                Arbitraries.strings()
                                        .withCharRange('\u0000', '\u00ff')
                                        .ofLength(3),
                                bytes)
                        .as(RespValue.Verbatim::new));

        Arbitrary<RespValue> recursive = Arbitraries.recursive(
                () -> leaves.map(RespValue::new),
                nested -> {
                    Arbitrary<RespValue> array = Combinators
                            .combine(nested.list().ofMaxSize(4), booleans)
                            .as((items, streamed) -> new RespValue(
                                    new RespValue.Aggregate(
                                            RespValue.AggregateKind.ARRAY,
                                            items,
                                            streamed)));
                    Arbitrary<RespValue> set = Combinators
                            .combine(nested.list().ofMaxSize(4), booleans)
                            .as((items, streamed) -> new RespValue(
                                    new RespValue.Aggregate(SET, items, streamed)));
                    Arbitrary<RespValue> map = Combinators
                            .combine(nested.list().ofMaxSize(4), booleans)
                            .as((items, streamed) -> new RespValue(
                                    new RespValue.Aggregate(MAP, duplicateEach(items), streamed)));
                    Arbitrary<RespValue> push = nested.list()
                            .ofMaxSize(4)
                            .map(items -> {
                                List<RespValue> values = new ArrayList<>();
                                values.add(RespValue.bulk("message"));
                                values.addAll(items);
                                return new RespValue(new RespValue.Aggregate(
                                        PUSH, values, false));
                            });
                    return Arbitraries.oneOf(array, set, map, push);
                },
                0,
                3);

        Arbitrary<List<RespValue>> attributes = lineSafe.list()
                .ofMaxSize(3)
                .map(values -> {
                    List<RespValue> pairs = new ArrayList<>(values.size() * 2);
                    for (String value : values) {
                        pairs.add(RespValue.bulk("attr"));
                        pairs.add(RespValue.bulk(value));
                    }
                    return pairs;
                });
        return recursive.flatMap(value ->
                attributes.map(values -> new RespValue(values, value.body())));
    }

    @Provide
    Arbitrary<List<String>> arguments() {
        return Arbitraries.strings()
                .withCharRange('\u0000', '\u00ff')
                .ofMaxLength(30)
                .list()
                .ofMinSize(1)
                .ofMaxSize(5);
    }

    private static List<RespValue> duplicateEach(List<RespValue> values) {
        List<RespValue> pairs = new ArrayList<>(values.size() * 2);
        for (RespValue value : values) {
            pairs.add(value);
            pairs.add(value);
        }
        return pairs;
    }

    private static String escapeEachByte(String value) {
        if (value.isEmpty()) {
            return "\"\"";
        }
        StringBuilder encoded = new StringBuilder(value.length() * 4);
        for (char ch : value.toCharArray()) {
            encoded.append("\\x")
                    .append(String.format("%02x", (int) ch & 0xff));
        }
        return encoded.toString();
    }
}

