package dev.example.eventsourcing;

import com.fasterxml.jackson.annotation.JsonIgnore;
import com.fasterxml.jackson.annotation.JsonTypeInfo;

/**
 * A domain fact. Implementations should be immutable (ideally records) and
 * carry everything needed to apply the fact to an aggregate.
 */
@JsonTypeInfo(use = JsonTypeInfo.Id.NAME, property = "event_type")
public interface DomainEvent {

    @JsonIgnore
    EventType eventType();
}
