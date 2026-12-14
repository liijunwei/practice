package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.NoTransitionException;

import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class StateTransitionResolverTest {

    private enum TestEventType implements EventType {
        OPEN("open", "Open"),
        CLOSE("close", "Close");

        private final String code;
        private final String name;

        TestEventType(String code, String name) {
            this.code = code;
            this.name = name;
        }

        @Override
        public String code() {
            return code;
        }

        @Override
        public String displayName() {
            return name;
        }
    }

    private static final EventType OPEN = TestEventType.OPEN;
    private static final EventType CLOSE = TestEventType.CLOSE;

    @Test
    void followsAllowedTransition() {
        Machine machine = new Machine("new", List.of(
                new Transition<>("new", "open", OPEN),
                new Transition<>("open", "closed", CLOSE)));

        assertEquals("open", StateTransitionResolver.nextState(machine, OPEN));
        assertEquals("new", machine.currentState());
    }

    @Test
    void rejectsEventWithoutTransitionFromCurrentState() {
        Machine machine = new Machine("new", List.of(
                new Transition<>("open", "closed", CLOSE)));

        NoTransitionException error = assertThrows(NoTransitionException.class,
                () -> StateTransitionResolver.nextState(machine, CLOSE));
        assertEquals("new", error.state());
        assertEquals(CLOSE, error.eventType());
    }

    private record Machine(String currentState, List<Transition<String>> transitions)
            implements StateMachine<String> {
    }
}
