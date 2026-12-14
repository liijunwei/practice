package dev.example.account.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

public enum AccountEventType implements EventType {

    ACCOUNT_CREATED("account.created", "账户已创建", AccountCreated.class),
    BALANCE_CHANGED("account.balance_changed", "余额已变更", BalanceChanged.class);

    private final String code;
    private final String name;
    private final Class<? extends DomainEvent> eventClass;

    AccountEventType(String code, String name, Class<? extends DomainEvent> eventClass) {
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
