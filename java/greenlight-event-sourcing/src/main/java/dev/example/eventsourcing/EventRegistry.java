package dev.example.eventsourcing;

import dev.example.eventsourcing.exception.EventNotRegisteredException;

import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.Map;
import java.util.Objects;
import java.util.Set;

/**
 * Maps persisted event-type codes to the event-type descriptor and the Java
 * class used to deserialize the payload. Only explicitly registered types can
 * be reconstructed from the event store.
 */
public final class EventRegistry {

    private final Map<String, Registration> registrationsByCode;

    private EventRegistry(Map<String, Registration> registrationsByCode) {
        this.registrationsByCode = Map.copyOf(registrationsByCode);
    }

    public static Builder builder() {
        return new Builder();
    }

    /**
     * Resolves a persisted event-type code to its registered enum/type object.
     */
    public EventType typeOf(String code) {
        Objects.requireNonNull(code, "code");
        Registration registration = registrationsByCode.get(code);
        if (registration == null) {
            throw new EventNotRegisteredException(code);
        }
        return registration.eventType();
    }

    public Class<? extends DomainEvent> classOf(EventType eventType) {
        Objects.requireNonNull(eventType, "eventType");
        Registration registration = registrationsByCode.get(eventType.code());
        if (registration == null) {
            throw new EventNotRegisteredException(eventType.code());
        }
        return registration.eventClass();
    }

    public Set<EventType> eventTypes() {
        Set<EventType> eventTypes = new LinkedHashSet<>();
        for (Registration registration : registrationsByCode.values()) {
            eventTypes.add(registration.eventType());
        }
        return Set.copyOf(eventTypes);
    }

    public static final class Builder {

        private final Map<String, Registration> registrationsByCode = new LinkedHashMap<>();
        private final Set<Class<? extends DomainEvent>> eventClasses = new HashSet<>();

        private Builder() {
        }

        public Builder register(EventType eventType, Class<? extends DomainEvent> eventClass) {
            Objects.requireNonNull(eventType, "eventType");
            Objects.requireNonNull(eventClass, "eventClass");
            String code = eventType.code();
            if (code == null || code.isBlank()) {
                throw new IllegalArgumentException("event type code must not be blank");
            }
            if (registrationsByCode.containsKey(code)) {
                throw new IllegalArgumentException("event code already registered: " + code);
            }
            if (!eventClasses.add(eventClass)) {
                throw new IllegalArgumentException("event class already registered: " + eventClass.getName());
            }
            registrationsByCode.put(code, new Registration(eventType, eventClass));
            return this;
        }

        public EventRegistry build() {
            return new EventRegistry(registrationsByCode);
        }
    }

    private record Registration(EventType eventType, Class<? extends DomainEvent> eventClass) {
    }
}
