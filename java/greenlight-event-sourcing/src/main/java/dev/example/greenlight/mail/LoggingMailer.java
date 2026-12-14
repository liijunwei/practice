package dev.example.greenlight.mail;

import dev.example.greenlight.users.User;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty;
import org.springframework.stereotype.Component;

/**
 * Default mailer used when email sending is disabled. The activation token is
 * also returned in the registration response in that mode.
 */
@Component
@ConditionalOnProperty(prefix = "greenlight.mail", name = "enabled",
        havingValue = "false", matchIfMissing = true)
public class LoggingMailer implements Mailer {

    private static final Logger log = LoggerFactory.getLogger(LoggingMailer.class);

    @Override
    public void sendActivationEmail(User user, String activationToken) {
        log.info("email sending disabled; activation token for user {} ({}): {}",
                user.id(), user.email(), activationToken);
    }
}
