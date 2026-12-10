package dev.example.redis;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.time.Instant;
import java.util.List;
import net.jqwik.api.Arbitraries;
import net.jqwik.api.Arbitrary;
import net.jqwik.api.ForAll;
import net.jqwik.api.Property;
import net.jqwik.api.Provide;

class StorePropertyTest {
    @Property(tries = 300)
    void lastSetWins(
            @ForAll("names") String key,
            @ForAll("values") String first,
            @ForAll("values") String second
    ) throws Exception {
        Store store = new Store();

        store.set(key, first);
        store.set(key, second);

        assertEquals(second, store.get(key).orElseThrow());
    }

    @Property(tries = 300)
    void hashWritesRemainReadable(
            @ForAll("names") String key,
            @ForAll("names") String field,
            @ForAll("values") String value
    ) throws Exception {
        Store store = new Store();

        boolean created = store.hset(key, field, value);

        assertTrue(created);
        assertFalse(store.hset(key, field, value));
        assertEquals(value, store.hget(key, field).orElseThrow());
        assertTrue(store.hgetall(key).containsAll(List.of(field, value)));
    }

    @Property(tries = 300)
    void publishedSnapshotsNeverObserveLaterWrites(
            @ForAll("names") String key,
            @ForAll("values") String value,
            @ForAll("values") String replacement
    ) {
        Store store = new Store();
        store.set(key, value);

        Store.Snapshot before = store.snapshot(Instant.now());
        store.set(key, replacement);
        Store.Snapshot after = store.snapshot(Instant.now());

        assertEquals(value, before.stringValues().get(key));
        assertEquals(replacement, after.stringValues().get(key));
    }

    @Provide
    Arbitrary<String> names() {
        return Arbitraries.strings()
                .withCharRange('\u0000', '\u00ff')
                .ofMaxLength(20);
    }

    @Provide
    Arbitrary<String> values() {
        return Arbitraries.strings()
                .withCharRange('\u0000', '\u00ff')
                .ofMaxLength(80);
    }
}
