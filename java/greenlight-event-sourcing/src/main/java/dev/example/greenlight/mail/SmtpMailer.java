package dev.example.greenlight.mail;

import dev.example.greenlight.config.GreenlightProperties;
import dev.example.greenlight.users.User;
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty;
import org.springframework.mail.SimpleMailMessage;
import org.springframework.mail.javamail.JavaMailSender;
import org.springframework.stereotype.Component;

import java.util.Objects;

@Component
@ConditionalOnProperty(prefix = "greenlight.mail", name = "enabled", havingValue = "true")
public class SmtpMailer implements Mailer {

    private final JavaMailSender mailSender;
    private final GreenlightProperties properties;

    public SmtpMailer(JavaMailSender mailSender, GreenlightProperties properties) {
        this.mailSender = Objects.requireNonNull(mailSender, "mailSender");
        this.properties = Objects.requireNonNull(properties, "properties");
    }

    @Override
    public void sendActivationEmail(User user, String activationToken) {
        SimpleMailMessage message = new SimpleMailMessage();
        message.setFrom(properties.getMail().getSender());
        message.setTo(user.email());
        message.setSubject("Welcome to greenlight! (user#" + user.id() + ")");
        message.setText("""
                Hi,

                Thanks for signing up. Please activate your account with:

                {"token": "%s"}

                This is a one-time token and it expires in 3 days.

                The greenlight team.
                """.formatted(activationToken));
        mailSender.send(message);
    }
}
