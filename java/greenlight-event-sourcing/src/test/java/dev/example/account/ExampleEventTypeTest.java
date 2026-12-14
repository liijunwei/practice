package dev.example.account;

import dev.example.account.debithold.events.DebitHoldEventType;
import dev.example.account.events.AccountEventType;
import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.config.BeanDefinition;
import org.springframework.context.annotation.ClassPathScanningCandidateComponentProvider;
import org.springframework.core.type.filter.AssignableTypeFilter;

import java.util.Arrays;
import java.util.HashSet;
import java.util.Set;
import java.util.stream.Stream;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

/**
 * Guards the event type metadata: every event class in the account packages
 * must be referenced by an EventType enum, and vice versa.
 */
class ExampleEventTypeTest {

    @Test
    void eventTypeEnumsAndDomainEventClassesMatch() throws Exception {
        Set<Class<?>> eventClasses = domainEventClassesInAccountPackages();
        Set<Class<?>> declaredClasses = new HashSet<>();
        eventTypes().forEach(type -> declaredClasses.add(type.eventClass()));

        assertFalse(eventClasses.isEmpty());
        assertEquals(eventClasses, declaredClasses);
    }

    @Test
    void everyEventTypeHasStableCodeAndDisplayName() {
        eventTypes().forEach(type -> {
            assertFalse(type.code().isBlank(), type.code());
            assertFalse(type.displayName().isBlank(), type.code());
            assertTrue(DomainEvent.class.isAssignableFrom(type.eventClass()), type.code());
        });
    }

    private static Stream<EventType> eventTypes() {
        return Stream.concat(
                Arrays.stream(AccountEventType.values()),
                Arrays.stream(DebitHoldEventType.values()));
    }

    private static Set<Class<?>> domainEventClassesInAccountPackages() throws Exception {
        ClassPathScanningCandidateComponentProvider scanner =
                new ClassPathScanningCandidateComponentProvider(false);
        scanner.addIncludeFilter(new AssignableTypeFilter(DomainEvent.class));

        Set<Class<?>> classes = new HashSet<>();
        for (BeanDefinition candidate : scanner.findCandidateComponents("dev.example.account")) {
            classes.add(Class.forName(candidate.getBeanClassName()));
        }
        return classes;
    }
}
