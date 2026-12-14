package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.NoTransitionException;

import java.util.Objects;

public final class StateTransitionResolver {

    private StateTransitionResolver() {
    }

    /**
     * Returns the state reached by applying {@code eventType} to the current
     * state, or throws {@link NoTransitionException} when the event is not
     * allowed.
     */
    public static <S> S nextState(StateMachine<S> stateMachine, EventType eventType) {
        Objects.requireNonNull(stateMachine, "stateMachine");
        Objects.requireNonNull(eventType, "eventType");

        S currentState = stateMachine.currentState();
        for (Transition<S> transition : stateMachine.transitions()) {
            if (transition.fromState().equals(currentState)
                    && transition.eventType().equals(eventType)) {
                return transition.toState();
            }
        }
        throw new NoTransitionException(currentState, eventType);
    }
}
