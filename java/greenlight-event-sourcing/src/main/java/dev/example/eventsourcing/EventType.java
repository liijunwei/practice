package dev.example.eventsourcing;

/**
 * Descriptor of a persisted event type.
 *
 * <p>Implementations are normally domain enums. {@link #code()} is the stable
 * value persisted in the event store and must not change when the enum
 * constant or Java class is renamed. {@link #displayName()} is a
 * human-readable label and is never used for persistence.</p>
 *
 * <p>{@link #eventClass()} binds the type to its payload class for Jackson
 * subtype registration, so the event type enum is the single place describing
 * the persisted code and the Java event class.</p>
 *
 * <p>The accessor is called {@code displayName()} rather than {@code name()}
 * because {@link Enum#name()} is final and already returns the Java constant
 * name.</p>
 */
public interface EventType {

    String code();

    String displayName();

    Class<? extends DomainEvent> eventClass();
}
