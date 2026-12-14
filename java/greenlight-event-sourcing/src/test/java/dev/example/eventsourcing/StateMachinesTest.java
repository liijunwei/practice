package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.NoTransitionException;

import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class StateMachinesTest {

    private static final EventType OPEN = EventType.of("open");
    private static final EventType CLOSE = EventType.of("close");

    @Test
    void followsAllowedTransition() {
        Machine machine = new Machine("new", List.of(
                new Transition<>("new", "open", OPEN),
                new Transition<>("open", "closed", CLOSE)));

        assertEquals("open", StateMachines.nextState(machine, OPEN));
        assertEquals("new", machine.currentState());
    }

    @Test
    void rejectsEventWithoutTransitionFromCurrentState() {
        Machine machine = new Machine("new", List.of(
                new Transition<>("open", "closed", CLOSE)));

        NoTransitionException error = assertThrows(NoTransitionException.class,
                () -> StateMachines.nextState(machine, CLOSE));
        assertEquals("new", error.state());
        assertEquals(CLOSE, error.eventType());
    }

    private record Machine(String currentState, List<Transition<String>> transitions)
            implements StateMachine<String> {
    }
}
