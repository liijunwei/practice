package dev.example.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.SerializationFeature;
import dev.example.eventsourcing.EventRegistry;
import dev.example.eventsourcing.EventStore;
import dev.example.account.events.AccountCreated;
import dev.example.account.events.AccountEventType;
import dev.example.account.events.BalanceChanged;
import dev.example.account.debithold.events.DebitHoldCreated;
import dev.example.account.debithold.events.DebitHoldEventType;
import dev.example.account.debithold.events.DebitHoldReleased;
import dev.example.account.debithold.events.DebitHoldReturned;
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
    public EventRegistry eventRegistry() {
        // Every event type persisted in the store must be registered here.
        // When adding an event record, add it to this registry as well.
        return EventRegistry.builder()
                .register(AccountEventType.ACCOUNT_CREATED, AccountCreated.class)
                .register(AccountEventType.BALANCE_CHANGED, BalanceChanged.class)
                .register(DebitHoldEventType.DEBIT_HOLD_CREATED, DebitHoldCreated.class)
                .register(DebitHoldEventType.DEBIT_HOLD_RETURNED, DebitHoldReturned.class)
                .register(DebitHoldEventType.DEBIT_HOLD_RELEASED, DebitHoldReleased.class)
                .build();
    }

    @Bean
    public JacksonEventPayloadCodec eventPayloadCodec(EventRegistry registry, ObjectMapper objectMapper) {
        // Event payload JSON is part of the persisted contract, so its naming
        // and number rendering are pinned here instead of depending on the web
        // layer's Jackson settings.
        ObjectMapper eventMapper = objectMapper.copy()
                .setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE)
                .disable(SerializationFeature.WRITE_DATES_AS_TIMESTAMPS)
                .enable(SerializationFeature.WRITE_BIGDECIMAL_AS_PLAIN);
        return new JacksonEventPayloadCodec(registry, eventMapper);
    }

    @Bean
    public EventStore eventStore(
            EventMapper eventMapper,
            EventRegistry eventRegistry,
            JacksonEventPayloadCodec codec) {
        return new MyBatisEventStore(eventMapper, eventRegistry, codec);
    }
}
