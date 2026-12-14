package dev.example.account.events;

import dev.example.eventsourcing.EventType;

public enum AccountEventType implements EventType {

    ACCOUNT_CREATED("account.created", "账户已创建"),
    BALANCE_CHANGED("account.balance_changed", "余额已变更");

    private final String code;
    private final String name;

    AccountEventType(String code, String name) {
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

    @Override
    public String toString() {
        return code;
    }
}
