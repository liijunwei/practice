package dev.example.greenlight.eventsourcing;

import java.util.List;

/**
 * Describes the states an aggregate may be in and which events are valid in
 * each state.
 */
public interface StateMachine<S> {

    S currentState();

    List<Transition<S>> transitions();
}
