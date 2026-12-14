package dev.example.greenlight.auth;

import dev.example.greenlight.users.User;
import dev.example.greenlight.users.UserStatus;

public record CurrentUser(long id, String name, String email, UserStatus status) {

    public static CurrentUser from(User user) {
        return new CurrentUser(user.id(), user.name(), user.email(), user.status());
    }
}
