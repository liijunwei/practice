package dev.example.greenlight.eventsourcing.example;

public class NotEnoughBalanceException extends RuntimeException {

    public NotEnoughBalanceException() {
        super("not enough balance");
    }
}
