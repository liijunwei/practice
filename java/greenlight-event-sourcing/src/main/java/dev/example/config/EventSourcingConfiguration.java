package dev.example.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.SerializationFeature;
import com.fasterxml.jackson.databind.jsontype.NamedType;
import com.fasterxml.jackson.databind.module.SimpleModule;
import dev.example.account.events.AccountEventType;
import dev.example.account.debithold.events.DebitHoldEventType;
import dev.example.eventsourcing.EventStore;
import dev.example.eventsourcing.EventType;
import dev.example.eventsourcing.jackson.JacksonEventPayloadCodec;
import dev.example.eventsourcing.mybatis.EventMapper;
import dev.example.eventsourcing.mybatis.MyBatisEventStore;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;

import java.time.Clock;

@Configuration
public class EventSourcingConfiguration {

    @Bean
    public Clock clock() {
        return Clock.systemUTC();
    }

    @Bean
    public JacksonEventPayloadCodec eventPayloadCodec(ObjectMapper objectMapper) {
        // Event payload JSON is part of the persisted contract, so its naming
        // and number rendering are pinned here instead of depending on the web
        // layer's Jackson settings.
        ObjectMapper eventMapper = objectMapper.copy()
                .setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE)
                .disable(SerializationFeature.WRITE_DATES_AS_TIMESTAMPS)
                .enable(SerializationFeature.WRITE_BIGDECIMAL_AS_PLAIN);
        SimpleModule subtypes = new SimpleModule("domain-event-subtypes");
        registerSubtypes(subtypes, AccountEventType.values());
        registerSubtypes(subtypes, DebitHoldEventType.values());
        eventMapper.registerModule(subtypes);
        return new JacksonEventPayloadCodec(eventMapper);
    }

    @Bean
    public EventStore eventStore(
            EventMapper eventMapper,
            JacksonEventPayloadCodec codec) {
        return new MyBatisEventStore(eventMapper, codec);
    }

    private static void registerSubtypes(SimpleModule module, EventType... eventTypes) {
        for (EventType eventType : eventTypes) {
            module.registerSubtypes(new NamedType(eventType.eventClass(), eventType.code()));
        }
    }
}
