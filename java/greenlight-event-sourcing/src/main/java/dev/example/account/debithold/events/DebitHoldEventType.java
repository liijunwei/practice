package dev.example.account.debithold.events;

import dev.example.eventsourcing.EventType;

public enum DebitHoldEventType implements EventType {

    DEBIT_HOLD_CREATED("debit_hold.created", "冻结已创建"),
    DEBIT_HOLD_RETURNED("debit_hold.returned", "冻结已返还"),
    DEBIT_HOLD_RELEASED("debit_hold.released", "冻结已释放");

    private final String code;
    private final String name;

    DebitHoldEventType(String code, String name) {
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
