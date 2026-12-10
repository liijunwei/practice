package dev.example.redis;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class AofTest {
    @TempDir
    Path directory;

    @Test
    void persistsAndReplaysCommands() throws Exception {
        Path path = directory.resolve("database.aof");
        Server first = new Server();
        Aof aof = Aof.open(path);
        first.setPersistence(aof);

        assertEquals(RespValue.simple("OK"), execute(first, true, "SET", "admin", "ahmed"));
        assertEquals(RespValue.integer(1), execute(first, true, "HSET", "users", "u1", "Ahmed"));
        aof.close();

        Aof replayed = Aof.open(path);
        Server second = new Server();
        replayed.read(second::applyRequest);
        try (replayed) {
            assertEquals(RespValue.bulk("ahmed"), execute(second, false, "GET", "admin"));
            assertEquals(RespValue.bulk("Ahmed"), execute(second, false, "HGET", "users", "u1"));
        }
    }

    @Test
    void persistFailureDoesNotChangeMemory() throws Exception {
        Aof aof = Aof.open(directory.resolve("database.aof"));
        aof.close();
        Server server = new Server();
        server.setPersistence(aof);

        RespValue reply = execute(server, true, "SET", "admin", "ahmed");

        assertTrue(reply.isError());
        assertEquals(RespValue.nullValue(), execute(server, false, "GET", "admin"));
    }

    @Test
    void replaysOverwritesAndSkipsRejectedWrites() throws Exception {
        Path path = directory.resolve("database.aof");
        Aof aof = Aof.open(path);
        Server first = new Server();
        first.setPersistence(aof);

        execute(first, true, "HSET", "shared", "field", "value");
        execute(first, true, "SET", "shared", "text");
        assertEquals(Server.wrongTypeReply(), execute(first, true, "HSET", "shared", "ignored", "value"));
        aof.close();

        Aof replayed = Aof.open(path);
        Server second = new Server();
        replayed.read(second::applyRequest);
        try (replayed) {
            assertEquals(RespValue.bulk("text"), execute(second, false, "GET", "shared"));
            assertEquals(Server.wrongTypeReply(), execute(second, false, "HGETALL", "shared"));
        }
    }

    @Test
    void concurrentWritesMatchReplay() throws Exception {
        Path path = directory.resolve("database.aof");
        Aof aof = Aof.open(path);
        Server first = new Server();
        first.setPersistence(aof);
        ExecutorService executor = Executors.newFixedThreadPool(8);
        CountDownLatch start = new CountDownLatch(1);

        for (int index = 0; index < 50; index++) {
            int value = index;
            executor.submit(() -> {
                start.await();
                return execute(first, true, "SET", "counter", Integer.toString(value));
            });
        }
        start.countDown();
        executor.shutdown();
        assertTrue(executor.awaitTermination(5, TimeUnit.SECONDS));
        aof.close();

        Aof replayed = Aof.open(path);
        Server second = new Server();
        replayed.read(second::applyRequest);
        try (replayed) {
            assertEquals(
                    execute(first, false, "GET", "counter"),
                    execute(second, false, "GET", "counter"));
        }
    }

    @Test
    void rewritesCompactlyAndAcceptsLaterWrites() throws Exception {
        Path path = directory.resolve("database.aof");
        Aof aof = Aof.open(path);
        Server server = new Server();
        server.setPersistence(aof);

        for (int index = 0; index < 20; index++) {
            execute(server, true, "SET", "counter", Integer.toString(index));
            execute(server, true, "HSET", "users", "name", Integer.toString(index));
        }
        execute(server, true, "HSET", "users", "role", "admin");
        execute(server, true, "EXPIRE", "users", "30");

        long before = Files.size(path);
        assertEquals(RespValue.simple("OK"), execute(server, false, "BGREWRITEAOF"));
        assertTrue(Files.size(path) < before);

        execute(server, true, "SET", "after", "rewrite");
        aof.close();

        Aof replayed = Aof.open(path);
        Server restored = new Server();
        replayed.read(restored::applyRequest);
        try (replayed) {
            assertEquals(RespValue.bulk("19"), execute(restored, false, "GET", "counter"));
            assertEquals(RespValue.bulk("19"), execute(restored, false, "HGET", "users", "name"));
            assertEquals(RespValue.bulk("admin"), execute(restored, false, "HGET", "users", "role"));
            assertEquals(RespValue.bulk("rewrite"), execute(restored, false, "GET", "after"));
            long ttl = ((RespValue.IntegerValue) execute(restored, false, "TTL", "users").body()).value();
            assertTrue(ttl >= 29);
        }

        try (var files = Files.list(directory)) {
            assertFalse(files.anyMatch(file -> file.getFileName().toString().contains(".rewrite-")));
        }
    }

    @Test
    void persistsDeletesAndExpirations() throws Exception {
        Path path = directory.resolve("database.aof");
        Aof aof = Aof.open(path);
        Server server = new Server();
        server.setPersistence(aof);

        execute(server, true, "SET", "expiring", "value");
        execute(server, true, "EXPIRE", "expiring", "30");
        execute(server, true, "SET", "deleted", "value");
        execute(server, true, "DEL", "deleted");
        aof.close();

        Aof replayed = Aof.open(path);
        Server restored = new Server();
        replayed.read(restored::applyRequest);
        try (replayed) {
            assertTrue(((RespValue.IntegerValue) execute(restored, false, "TTL", "expiring").body()).value()
                    >= 29);
            assertEquals(RespValue.integer(0), execute(restored, false, "EXISTS", "deleted"));
        }
    }

    @Test
    void rewriteFailsWithoutChangingClosedLog() throws Exception {
        Path path = directory.resolve("database.aof");
        Aof aof = Aof.open(path);
        try (aof) {
            aof.write(Server.bulkCommand("SET", "key", "value"));
        }
        long size = Files.size(path);

        assertThrowsIo(() -> aof.rewrite(List.of()));
        assertEquals(size, Files.size(path));
    }

    private static RespValue execute(Server server, boolean persist, String... args) {
        return server.executeCommand(Server.bulkCommand(args), persist, new ConnectionState());
    }

    private static void assertThrowsIo(ThrowingRunnable action) {
        try {
            action.run();
            throw new AssertionError("expected IOException");
        } catch (IOException expected) {
            // expected
        }
    }

    @FunctionalInterface
    private interface ThrowingRunnable {
        void run() throws IOException;
    }
}
