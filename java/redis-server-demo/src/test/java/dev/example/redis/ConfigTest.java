package dev.example.redis;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.nio.file.Path;
import org.junit.jupiter.api.Test;

class ConfigTest {
    @Test
    void parsesDefaultAndExplicitAofPaths() {
        assertEquals(Config.DEFAULT_AOF_PATH, Config.parse(new String[0]).aofPath());
        assertEquals(
                Path.of("/tmp/redis-test.aof"),
                Config.parse(new String[]{"--aof", "/tmp/redis-test.aof"}).aofPath());
        assertEquals(
                Path.of("/tmp/redis-test.aof"),
                Config.parse(new String[]{"-aof=/tmp/redis-test.aof"}).aofPath());
        assertNull(Config.parse(new String[]{"-aof", ""}).aofPath());
    }

    @Test
    void rejectsUnknownOrIncompleteArguments() {
        assertThrows(IllegalArgumentException.class,
                () -> Config.parse(new String[]{"--port", "6380"}));
        assertThrows(IllegalArgumentException.class,
                () -> Config.parse(new String[]{"--aof"}));
    }
}
