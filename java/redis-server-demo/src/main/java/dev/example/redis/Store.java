package dev.example.redis;

import java.time.Instant;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.concurrent.atomic.AtomicReference;

/**
 * Lock-free reads over an immutable database snapshot.
 *
 * <p>Writes publish a complete replacement state with compare-and-set. Expired
 * entries are logically absent immediately.</p>
 *
 * <p>shortcut: expired entries stay allocated until touched or overwritten;
 * add periodic compaction if expiration-heavy workloads make that material.</p>
 */
final class Store {
    private final AtomicReference<State> state = new AtomicReference<>(State.empty());

    void set(String key, String value) {
        state.updateAndGet(current -> current.put(
                key,
                new Entry(new StringData(value), null)));
    }

    Optional<String> get(String key) throws WrongTypeException {
        Entry entry = liveEntry(state.get(), key, Instant.now());
        if (entry == null) {
            return Optional.empty();
        }
        if (!(entry.data() instanceof StringData data)) {
            throw new WrongTypeException();
        }
        return Optional.of(data.value());
    }

    void checkHash(String key) throws WrongTypeException {
        Entry entry = liveEntry(state.get(), key, Instant.now());
        if (entry != null && !(entry.data() instanceof HashData)) {
            throw new WrongTypeException();
        }
    }

    boolean hset(String key, String field, String value) throws WrongTypeException {
        while (true) {
            State current = state.get();
            Entry entry = liveEntry(current, key, Instant.now());
            if (entry != null && !(entry.data() instanceof HashData)) {
                throw new WrongTypeException();
            }

            HashData hash = entry == null
                    ? new HashData(Map.of())
                    : (HashData) entry.data();
            boolean added = !hash.fields().containsKey(field);
            Map<String, String> fields = new HashMap<>(hash.fields());
            fields.put(field, value);
            State next = current.put(
                    key,
                    new Entry(
                            new HashData(fields),
                            entry == null ? null : entry.expiresAt()));
            if (state.compareAndSet(current, next)) {
                return added;
            }
        }
    }

    Optional<String> hget(String key, String field) throws WrongTypeException {
        Entry entry = liveEntry(state.get(), key, Instant.now());
        if (entry == null) {
            return Optional.empty();
        }
        if (!(entry.data() instanceof HashData hash)) {
            throw new WrongTypeException();
        }
        return Optional.ofNullable(hash.fields().get(field));
    }

    List<String> hgetall(String key) throws WrongTypeException {
        Entry entry = liveEntry(state.get(), key, Instant.now());
        if (entry == null) {
            return List.of();
        }
        if (!(entry.data() instanceof HashData hash)) {
            throw new WrongTypeException();
        }
        List<String> values = new ArrayList<>(hash.fields().size() * 2);
        hash.fields().forEach((field, value) -> {
            values.add(field);
            values.add(value);
        });
        return List.copyOf(values);
    }

    long del(List<String> keys) {
        while (true) {
            State current = state.get();
            Instant now = Instant.now();
            Set<String> removed = new HashSet<>();
            for (String key : keys) {
                if (liveEntry(current, key, now) != null) {
                    removed.add(key);
                }
            }
            if (removed.isEmpty()) {
                return 0;
            }
            State next = current.removeKeys(removed);
            if (state.compareAndSet(current, next)) {
                return removed.size();
            }
        }
    }

    long exists(List<String> keys, Instant now) {
        State current = state.get();
        long count = 0;
        for (String key : keys) {
            if (liveEntry(current, key, now) != null) {
                count++;
            }
        }
        return count;
    }

    Ttl ttl(String key, Instant now) {
        Entry entry = liveEntry(state.get(), key, now);
        if (entry == null) {
            return new Ttl(false, Optional.empty());
        }
        return new Ttl(true, Optional.ofNullable(entry.expiresAt()));
    }

    boolean expireAt(String key, Instant expiresAt, Instant now) {
        while (true) {
            State current = state.get();
            Entry entry = liveEntry(current, key, now);
            if (entry == null) {
                return false;
            }
            State next = expiresAt.isAfter(now)
                    ? current.put(key, new Entry(entry.data(), expiresAt))
                    : current.remove(key);
            if (state.compareAndSet(current, next)) {
                return true;
            }
        }
    }

    Snapshot snapshot(Instant now) {
        State current = state.get();
        Map<String, String> strings = new HashMap<>();
        Map<String, Map<String, String>> hashes = new HashMap<>();
        Map<String, Instant> expirations = new HashMap<>();

        current.objects().forEach((key, entry) -> {
            if (isExpired(entry, now)) {
                return;
            }
            if (entry.expiresAt() != null) {
                expirations.put(key, entry.expiresAt());
            }
            if (entry.data() instanceof StringData data) {
                strings.put(key, data.value());
            } else if (entry.data() instanceof HashData hash) {
                hashes.put(key, hash.fields());
            }
        });
        return new Snapshot(strings, hashes, expirations);
    }

    private static Entry liveEntry(State current, String key, Instant now) {
        Entry entry = current.objects().get(key);
        return entry == null || isExpired(entry, now) ? null : entry;
    }

    private static boolean isExpired(Entry entry, Instant now) {
        return entry.expiresAt() != null && !now.isBefore(entry.expiresAt());
    }

    record State(Map<String, Entry> objects) {
        State {
            objects = Map.copyOf(objects);
        }

        static State empty() {
            return new State(Map.of());
        }

        State put(String key, Entry entry) {
            Map<String, Entry> next = new HashMap<>(objects);
            next.put(key, entry);
            return new State(next);
        }

        State remove(String key) {
            if (!objects.containsKey(key)) {
                return this;
            }
            Map<String, Entry> next = new HashMap<>(objects);
            next.remove(key);
            return new State(next);
        }

        State removeKeys(Set<String> keys) {
            Map<String, Entry> next = new HashMap<>(objects);
            next.keySet().removeAll(keys);
            return new State(next);
        }
    }

    sealed interface Data permits StringData, HashData {
    }

    record StringData(String value) implements Data {
    }

    record HashData(Map<String, String> fields) implements Data {
        HashData {
            fields = Map.copyOf(fields);
        }
    }

    record Entry(Data data, Instant expiresAt) {
    }

    record Ttl(boolean exists, Optional<Instant> expiresAt) {
    }

    record Snapshot(
            Map<String, String> stringValues,
            Map<String, Map<String, String>> hashes,
            Map<String, Instant> expirations
    ) {
        Snapshot {
            stringValues = Map.copyOf(stringValues);
            Map<String, Map<String, String>> immutableHashes = new HashMap<>();
            hashes.forEach((key, fields) -> immutableHashes.put(key, Map.copyOf(fields)));
            hashes = Map.copyOf(immutableHashes);
            expirations = Map.copyOf(expirations);
        }
    }

    static final class WrongTypeException extends Exception {
        WrongTypeException() {
            super("WRONGTYPE");
        }
    }
}
