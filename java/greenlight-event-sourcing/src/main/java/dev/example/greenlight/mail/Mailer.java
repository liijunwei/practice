package dev.example.greenlight.mail;

import dev.example.greenlight.users.User;

public interface Mailer {

    void sendActivationEmail(User user, String activationToken);
}
