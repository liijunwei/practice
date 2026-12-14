package dev.example.account;

import dev.example.config.EventSourcingConfiguration;
import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventRegistry;
import dev.example.eventsourcing.EventType;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.config.BeanDefinition;
import org.springframework.context.annotation.ClassPathScanningCandidateComponentProvider;
import org.springframework.core.type.filter.AssignableTypeFilter;

import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;

/**
 * Guards the extension rule: every event class under the account packages must
 * be registered in {@link EventSourcingConfiguration#eventRegistry()}.
 */
class ExampleEventRegistrationTest {

    @Test
    void allDomainEventsInAccountPackagesAreRegistered() throws Exception {
        EventRegistry registry = new EventSourcingConfiguration().eventRegistry();
        List<Class<?>> eventClasses = domainEventClassesInAccountPackages();

        assertFalse(eventClasses.isEmpty());
        for (Class<?> eventClass : eventClasses) {
            EventType eventType = eventTypeOf(eventClass);
            assertFalse(eventType.code().isBlank());
            assertFalse(eventType.displayName().isBlank());
            assertEquals(eventType, registry.typeOf(eventType.code()));
            assertEquals(eventClass, registry.classOf(eventType), eventClass.getName());
        }
    }

    private static List<Class<?>> domainEventClassesInAccountPackages() throws Exception {
        ClassPathScanningCandidateComponentProvider scanner =
                new ClassPathScanningCandidateComponentProvider(false);
        scanner.addIncludeFilter(new AssignableTypeFilter(DomainEvent.class));

        List<Class<?>> classes = new ArrayList<>();
        for (BeanDefinition candidate : scanner.findCandidateComponents("dev.example.account")) {
            classes.add(Class.forName(candidate.getBeanClassName()));
        }
        return classes;
    }

    private static EventType eventTypeOf(Class<?> eventClass) throws Exception {
        Field field = eventClass.getField("EVENT_TYPE");
        return (EventType) field.get(null);
    }
}
