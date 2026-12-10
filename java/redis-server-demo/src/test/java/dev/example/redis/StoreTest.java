package dev.example.redis;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.time.Instant;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;

class StoreTest {
    @Test
    void storesStringsAndHashes() throws Exception {
        Store store = new Store();
        store.set("admin", "ahmed");

        assertEquals("ahmed", store.get("admin").orElseThrow());
        assertTrue(store.hset("users", "u1", "Ahmed"));
        assertFalse(store.hset("users", "u1", "Ahmed"));
        assertEquals("Ahmed", store.hget("users", "u1").orElseThrow());
        assertEquals(List.of("u1", "Ahmed"), store.hgetall("users"));
    }

    @Test
    void enforcesKeyTypes() throws Exception {
        Store store = new Store();
        store.set("shared", "text");

        assertThrows(Store.WrongTypeException.class, () -> store.hget("shared", "field"));
        assertThrows(Store.WrongTypeException.class, () -> store.hgetall("shared"));
        assertThrows(Store.WrongTypeException.class, () -> store.hset("shared", "field", "value"));

        store.hset("hash", "field", "value");
        store.set("hash", "replacement");
        assertEquals("replacement", store.get("hash").orElseThrow());
        assertThrows(Store.WrongTypeException.class, () -> store.hgetall("hash"));
    }

    @Test
    void snapshotsAreIndependent() throws Exception {
        Store store = new Store();
        store.set("string", "value");
        store.hset("hash", "field", "value");

        Store.Snapshot snapshot = store.snapshot(Instant.now());
        store.set("string", "changed");
        store.hset("hash", "field", "changed");

        assertEquals("value", snapshot.stringValues().get("string"));
        assertEquals("value", snapshot.hashes().get("hash").get("field"));
    }

    @Test
    void appliesExpiryWithoutClearingHashTtlOnWrite() throws Exception {
        Instant now = Instant.now();
        Store store = new Store();
        store.hset("hash", "field", "value");
        Instant expiresAt = now.plusSeconds(10);

        assertTrue(store.expireAt("hash", expiresAt, now));
        store.hset("hash", "field", "changed");
        assertEquals(expiresAt, store.ttl("hash", now).expiresAt().orElseThrow());

        assertTrue(store.expireAt("hash", now, now));
        assertFalse(store.ttl("hash", now).exists());
    }

    @Test
    void snapshotIncludesLiveExpiryAndSkipsExpiredKeys() {
        Instant now = Instant.now();
        Store store = new Store();
        store.set("live", "value");
        store.set("expired", "value");
        store.expireAt("live", now.plusSeconds(60), now);
        store.expireAt("expired", now.minusSeconds(1), now);

        Store.Snapshot snapshot = store.snapshot(now);

        assertEquals(Map.of("live", "value"), snapshot.stringValues());
        assertEquals(now.plusSeconds(60), snapshot.expirations().get("live"));
    }
}

