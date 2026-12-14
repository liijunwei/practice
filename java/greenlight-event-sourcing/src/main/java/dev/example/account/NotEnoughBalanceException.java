package dev.example.account;

public class NotEnoughBalanceException extends RuntimeException {

    public NotEnoughBalanceException() {
        super("not enough balance");
    }
}
