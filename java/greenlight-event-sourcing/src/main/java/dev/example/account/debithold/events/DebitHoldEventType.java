package dev.example.account.debithold.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

public enum DebitHoldEventType implements EventType {

    DEBIT_HOLD_CREATED("debit_hold.created", "冻结已创建", DebitHoldCreated.class),
    DEBIT_HOLD_RETURNED("debit_hold.returned", "冻结已返还", DebitHoldReturned.class),
    DEBIT_HOLD_RELEASED("debit_hold.released", "冻结已释放", DebitHoldReleased.class);

    private final String code;
    private final String name;
    private final Class<? extends DomainEvent> eventClass;

    DebitHoldEventType(String code, String name, Class<? extends DomainEvent> eventClass) {
        this.code = code;
        this.name = name;
        this.eventClass = eventClass;
    }

    @Override
    public String code() {
        return code;
    }

    @Override
    public String displayName() {
        return name;
    }

    @Override
    public Class<? extends DomainEvent> eventClass() {
        return eventClass;
    }

    @Override
    public String toString() {
        return code;
    }
}
