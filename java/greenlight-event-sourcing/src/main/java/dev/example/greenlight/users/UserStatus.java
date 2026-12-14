package dev.example.greenlight.users;

public enum UserStatus {
    PENDING("pending"),
    ACTIVATED("activated");

    private final String value;

    UserStatus(String value) {
        this.value = value;
    }

    public String value() {
        return value;
    }

    public static UserStatus fromValue(String value) {
        for (UserStatus status : values()) {
            if (status.value.equals(value)) {
                return status;
            }
        }
        throw new IllegalArgumentException("unknown user status: " + value);
    }
}
