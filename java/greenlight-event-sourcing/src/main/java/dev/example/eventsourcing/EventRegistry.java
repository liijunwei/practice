package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.EventNotRegisteredException;

import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Objects;
import java.util.Set;

/**
 * Maps persisted event type names to the Java classes used to deserialize
 * them. It is the event-sourcing equivalent of a serializer whitelist: only
 * explicitly registered types can be reconstructed from the store.
 */
public final class EventRegistry {

    private final Map<EventType, Class<? extends DomainEvent>> classes;

    private EventRegistry(Map<EventType, Class<? extends DomainEvent>> classes) {
        this.classes = Map.copyOf(classes);
    }

    public static Builder builder() {
        return new Builder();
    }

    public Class<? extends DomainEvent> typeOf(EventType eventType) {
        Objects.requireNonNull(eventType, "eventType");
        Class<? extends DomainEvent> type = classes.get(eventType);
        if (type == null) {
            throw new EventNotRegisteredException(eventType);
        }
        return type;
    }

    public Set<EventType> eventTypes() {
        return classes.keySet();
    }

    public static final class Builder {

        private final Map<EventType, Class<? extends DomainEvent>> classes = new LinkedHashMap<>();

        private Builder() {
        }

        public Builder register(EventType eventType, Class<? extends DomainEvent> eventClass) {
            Objects.requireNonNull(eventType, "eventType");
            Objects.requireNonNull(eventClass, "eventClass");
            if (classes.containsKey(eventType)) {
                throw new IllegalArgumentException("event type already registered: " + eventType);
            }
            if (classes.containsValue(eventClass)) {
                throw new IllegalArgumentException("event class already registered: " + eventClass.getName());
            }
            classes.put(eventType, eventClass);
            return this;
        }

        public EventRegistry build() {
            Map<Class<? extends DomainEvent>, EventType> reverse = new HashMap<>();
            for (Map.Entry<EventType, Class<? extends DomainEvent>> entry : classes.entrySet()) {
                EventType previous = reverse.put(entry.getValue(), entry.getKey());
                if (previous != null) {
                    throw new IllegalArgumentException("event class registered twice: " + entry.getValue().getName());
                }
            }
            return new EventRegistry(classes);
        }
    }
}
