package dev.example.greenlight.eventsourcing.jackson;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import dev.example.greenlight.eventsourcing.DomainEvent;
import dev.example.greenlight.eventsourcing.EventRegistry;
import dev.example.greenlight.eventsourcing.EventSerializationException;
import dev.example.greenlight.eventsourcing.EventType;

import java.util.Objects;

/**
 * JSON codec for event payloads. Only the payload is encoded; aggregate
 * metadata lives in dedicated event-store columns.
 */
public final class JacksonEventPayloadCodec {

    private final EventRegistry registry;
    private final ObjectMapper objectMapper;

    public JacksonEventPayloadCodec(EventRegistry registry, ObjectMapper objectMapper) {
        this.registry = Objects.requireNonNull(registry, "registry");
        this.objectMapper = Objects.requireNonNull(objectMapper, "objectMapper");
    }

    public String encode(DomainEvent event) {
        Objects.requireNonNull(event, "event");
        try {
            return objectMapper.writeValueAsString(event);
        } catch (JsonProcessingException cause) {
            throw new EventSerializationException("failed to serialize event " + event.eventType(), cause);
        }
    }

    public DomainEvent decode(EventType eventType, String payload) {
        Objects.requireNonNull(eventType, "eventType");
        Objects.requireNonNull(payload, "payload");
        Class<? extends DomainEvent> eventClass = registry.typeOf(eventType);
        try {
            DomainEvent event = objectMapper.readValue(payload, eventClass);
            if (!eventType.equals(event.eventType())) {
                throw new EventSerializationException(
                        "payload type " + event.eventType() + " does not match column type " + eventType, null);
            }
            return event;
        } catch (JsonProcessingException cause) {
            throw new EventSerializationException("failed to deserialize event " + eventType, cause);
        }
    }
}
