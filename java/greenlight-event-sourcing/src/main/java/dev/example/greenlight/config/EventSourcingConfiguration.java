package dev.example.greenlight.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.SerializationFeature;
import dev.example.greenlight.eventsourcing.EventRegistry;
import dev.example.greenlight.eventsourcing.EventStore;
import dev.example.greenlight.eventsourcing.TransactionRunner;
import dev.example.greenlight.eventsourcing.example.account.AccountCreated;
import dev.example.greenlight.eventsourcing.example.account.BalanceChanged;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHoldCreated;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHoldReleased;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHoldReturned;
import dev.example.greenlight.eventsourcing.jackson.JacksonEventPayloadCodec;
import dev.example.greenlight.eventsourcing.jdbc.JdbcEventStore;
import dev.example.greenlight.eventsourcing.spring.SpringTransactionRunner;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.jdbc.core.JdbcOperations;
import org.springframework.transaction.PlatformTransactionManager;

import java.time.Clock;

@Configuration
public class EventSourcingConfiguration {

    @Bean
    public Clock clock() {
        return Clock.systemUTC();
    }

    @Bean
    public EventRegistry eventRegistry() {
        return EventRegistry.builder()
                .register(AccountCreated.EVENT_TYPE, AccountCreated.class)
                .register(BalanceChanged.EVENT_TYPE, BalanceChanged.class)
                .register(DebitHoldCreated.EVENT_TYPE, DebitHoldCreated.class)
                .register(DebitHoldReturned.EVENT_TYPE, DebitHoldReturned.class)
                .register(DebitHoldReleased.EVENT_TYPE, DebitHoldReleased.class)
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
    public TransactionRunner transactionRunner(PlatformTransactionManager transactionManager) {
        return new SpringTransactionRunner(transactionManager);
    }

    @Bean
    public EventStore eventStore(
            JdbcOperations jdbc,
            JacksonEventPayloadCodec codec,
            TransactionRunner transactions) {
        return new JdbcEventStore(jdbc, codec, transactions);
    }
}
