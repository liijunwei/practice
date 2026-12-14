package dev.example.eventsourcing.jackson;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.exception.EventSerializationException;

import java.util.Objects;

/**
 * JSON codec for event payloads. Only the payload is encoded; aggregate
 * metadata lives in dedicated event-store columns.
 */
public final class JacksonEventPayloadCodec {

    private final ObjectMapper objectMapper;

    public JacksonEventPayloadCodec(ObjectMapper objectMapper) {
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

    public DomainEvent decode(String payload) {
        Objects.requireNonNull(payload, "payload");
        try {
            return objectMapper.readValue(payload, DomainEvent.class);
        } catch (JsonProcessingException cause) {
            throw new EventSerializationException("failed to deserialize event payload", cause);
        }
    }
}
