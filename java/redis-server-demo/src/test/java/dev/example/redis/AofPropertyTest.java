package dev.example.redis;

import static org.junit.jupiter.api.Assertions.assertEquals;

import java.nio.file.Files;
import java.nio.file.Path;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import net.jqwik.api.Arbitraries;
import net.jqwik.api.Arbitrary;
import net.jqwik.api.Combinators;
import net.jqwik.api.ForAll;
import net.jqwik.api.Property;
import net.jqwik.api.Provide;

class AofPropertyTest {
    @Property(tries = 100)
    void arbitrarySetSequencesReplayToTheSameFinalValues(
            @ForAll("writes") List<Write> writes
    ) throws Exception {
        Path path = Files.createTempFile("redis-server-demo-", ".aof");
        try {
            Server original = new Server();
            try (Aof aof = Aof.open(path)) {
                original.setPersistence(aof);
                for (Write write : writes) {
                    assertEquals(
                            RespValue.simple("OK"),
                            execute(original, true, "SET", write.key(), write.value()));
                }
            }

            Map<String, String> expected = lastWrites(writes);
            Server replayed = new Server();
            try (Aof aof = Aof.open(path)) {
                aof.read(replayed::applyRequest);
            }
            expected.forEach((key, value) -> assertEquals(
                    RespValue.bulk(value),
                    execute(replayed, false, "GET", key)));
        } finally {
            Files.deleteIfExists(path);
        }
    }

    @Provide
    Arbitrary<List<Write>> writes() {
        Arbitrary<String> names = Arbitraries.strings()
                .withCharRange('\u0000', '\u00ff')
                .ofMaxLength(16);
        Arbitrary<String> values = Arbitraries.strings()
                .withCharRange('\u0000', '\u00ff')
                .ofMaxLength(64);
        return Combinators.combine(names, values)
                .as(Write::new)
                .list()
                .ofMaxSize(30);
    }

    private static Map<String, String> lastWrites(List<Write> writes) {
        Map<String, String> values = new LinkedHashMap<>();
        writes.forEach(write -> values.put(write.key(), write.value()));
        return values;
    }

    private static RespValue execute(Server server, boolean persist, String... args) {
        return server.executeCommand(
                Server.bulkCommand(args),
                persist,
                new ConnectionState());
    }

    private record Write(String key, String value) {
    }
}
