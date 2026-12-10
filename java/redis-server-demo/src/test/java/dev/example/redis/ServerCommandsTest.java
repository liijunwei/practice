package dev.example.redis;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.time.Duration;
import java.time.Instant;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;

class ServerCommandsTest {
    private final Server server = new Server();

    @Test
    void executesStringCommands() {
        assertEquals(RespValue.simple("PONG"), execute("PING"));
        assertEquals(RespValue.bulk("hello"), execute("PING", "hello"));
        assertEquals(RespValue.simple("OK"), execute("SET", "admin", "ahmed"));
        assertEquals(RespValue.bulk("ahmed"), execute("GET", "admin"));
        assertEquals(RespValue.nullValue(), execute("GET", "missing"));
        assertEquals(RespValue.error("ERR unknown command"), execute("UNKNOWN"));
    }

    @Test
    void executesHashCommandsAndWrongTypeChecks() {
        assertEquals(RespValue.integer(1), execute("HSET", "users", "u1", "Ahmed"));
        assertEquals(RespValue.integer(0), execute("HSET", "users", "u1", "Ahmed"));
        assertEquals(RespValue.bulk("Ahmed"), execute("HGET", "users", "u1"));

        RespValue all = execute("HGETALL", "users");
        assertEquals(List.of(RespValue.bulk("u1"), RespValue.bulk("Ahmed")),
                ((RespValue.Aggregate) all.body()).items());

        execute("SET", "shared", "text");
        assertEquals(Server.wrongTypeReply(), execute("HGET", "shared", "field"));
        assertEquals(Server.wrongTypeReply(), execute("HGETALL", "shared"));
        assertEquals(Server.wrongTypeReply(), execute("HSET", "shared", "field", "value"));
    }

    @Test
    void handlesDeletionExistsAndExpiration() throws Exception {
        execute("SET", "key", "value");
        assertEquals(RespValue.integer(2), execute("EXISTS", "key", "missing", "key"));
        assertEquals(RespValue.integer(-1), execute("TTL", "key"));
        assertEquals(RespValue.integer(1), execute("EXPIRE", "key", "10"));

        long ttl = ((RespValue.IntegerValue) execute("TTL", "key").body()).value();
        assertTrue(ttl >= 9 && ttl <= 10);

        assertEquals(RespValue.integer(1), execute("DEL", "key", "key"));
        assertEquals(RespValue.integer(-2), execute("TTL", "key"));
        assertEquals(RespValue.integer(0), execute("EXISTS", "key"));

        execute("HSET", "hash", "field", "value");
        execute("EXPIRE", "hash", "-1");
        assertEquals(RespValue.integer(0), execute("EXISTS", "hash"));
    }

    @Test
    void supportsAbsoluteExpiry() {
        execute("SET", "key", "value");
        long future = Instant.now().plusSeconds(10).toEpochMilli();

        assertEquals(RespValue.integer(1), execute("PEXPIREAT", "key", Long.toString(future)));
        long ttl = ((RespValue.IntegerValue) execute("TTL", "key").body()).value();
        assertTrue(ttl >= 9);
    }

    @Test
    void helloMutatesStateOnlyAfterValidation() {
        ConnectionState connection = new ConnectionState();
        RespValue reply = server.executeCommand(bulk("HELLO", "4"), false, connection);

        assertTrue(reply.isError());
        assertEquals(2, connection.protocolVersion);
        assertEquals("MAP", executeHelloKind(3));
        assertEquals("ARRAY", executeHelloKind(2));
    }

    @Test
    void buildsDeterministicAofCommands() {
        Store.Snapshot snapshot = new Store.Snapshot(
                Map.of("z", "last", "a", "first"),
                Map.of("hash", Map.of("b", "2", "a", "1")),
                Map.of());

        assertEquals(List.of(
                Server.commandArray("SET", "a", "first"),
                Server.commandArray("SET", "z", "last"),
                Server.commandArray("HSET", "hash", "a", "1"),
                Server.commandArray("HSET", "hash", "b", "2")),
                Server.buildAofCommands(snapshot));
    }

    @Test
    void validatesReplayCommands() throws Exception {
        assertEquals("SET",
                Server.validateReplayRequest(Server.commandArray("set", "key", "value")));
        assertEquals("DEL",
                Server.validateReplayRequest(Server.commandArray("DEL", "key")));
        assertTrue(org.junit.jupiter.api.Assertions.assertThrows(
                java.io.IOException.class,
                () -> Server.validateReplayRequest(Server.commandArray("GET", "key")))
                .getMessage().contains("unsupported"));
    }

    @Test
    void roundsTtlLikeRedis() {
        assertEquals(1, Server.ttlSeconds(Duration.ofMillis(1490)));
        assertEquals(60, Server.ttlSeconds(Duration.ofSeconds(60).minusMillis(1)));
        assertEquals(0, Server.ttlSeconds(Duration.ofMillis(400)));
        assertTrue(Server.expirationTime(Instant.now(), Long.MAX_VALUE).isEmpty());
    }

    private RespValue execute(String... args) {
        return server.executeCommand(bulk(args), false, new ConnectionState());
    }

    private String executeHelloKind(int version) {
        RespValue reply = server.executeCommand(
                bulk("HELLO", Integer.toString(version)), false, new ConnectionState());
        return ((RespValue.Aggregate) reply.body()).kind().name();
    }

    private static List<RespValue> bulk(String... args) {
        return Server.bulkCommand(args);
    }
}
