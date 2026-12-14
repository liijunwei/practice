package dev.example.greenlight.users;

import dev.example.greenlight.auth.InvalidCredentialsException;
import dev.example.greenlight.common.ValidationException;
import dev.example.greenlight.common.Validator;
import dev.example.greenlight.mail.Mailer;
import dev.example.greenlight.permissions.PermissionRepository;
import dev.example.greenlight.permissions.Permissions;
import dev.example.greenlight.tokens.IssuedToken;
import dev.example.greenlight.tokens.TokenService;
import dev.example.greenlight.tokens.Tokens;
import dev.example.greenlight.eventsourcing.TransactionRunner;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.time.Duration;
import java.util.Map;
import java.util.Objects;

@Service
public class UserService {

    private static final Logger log = LoggerFactory.getLogger(UserService.class);

    private static final Duration ACTIVATION_TTL = Duration.ofDays(3);
    private static final Duration AUTHENTICATION_TTL = Duration.ofHours(24);

    private final UserRepository users;
    private final PermissionRepository permissions;
    private final PasswordHasher passwordHasher;
    private final TokenService tokens;
    private final Mailer mailer;
    private final TransactionRunner transactions;

    public UserService(
            UserRepository users,
            PermissionRepository permissions,
            PasswordHasher passwordHasher,
            TokenService tokens,
            Mailer mailer,
            TransactionRunner transactions) {
        this.users = Objects.requireNonNull(users, "users");
        this.permissions = Objects.requireNonNull(permissions, "permissions");
        this.passwordHasher = Objects.requireNonNull(passwordHasher, "passwordHasher");
        this.tokens = Objects.requireNonNull(tokens, "tokens");
        this.mailer = Objects.requireNonNull(mailer, "mailer");
        this.transactions = Objects.requireNonNull(transactions, "transactions");
    }

    @Transactional
    public RegistrationResult register(RegisterUserRequest request) {
        UserValidator.validateRegistration(request);

        User user = users.insert(
                request.name(),
                request.email(),
                passwordHasher.hash(request.password()),
                UserStatus.PENDING);

        permissions.addForUser(user.id(), Permissions.MOVIES_READ);
        IssuedToken activationToken = tokens.create(
                user.id(), ACTIVATION_TTL, Tokens.SCOPE_ACTIVATION);

        String plaintext = activationToken.token();
        transactions.afterCommit(() -> {
            try {
                mailer.sendActivationEmail(user, plaintext);
            } catch (RuntimeException cause) {
                log.error("failed to send activation email to user {}", user.id(), cause);
            }
        });

        return new RegistrationResult(user, plaintext);
    }

    @Transactional
    public User activate(String plaintextToken) {
        validatePlaintextToken(plaintextToken);

        User user = users.findByToken(Tokens.SCOPE_ACTIVATION, plaintextToken)
                .orElseThrow(() -> new ValidationException(
                        Map.of("token", "invalid or expired activation token")));

        User activated = users.update(user.withStatus(UserStatus.ACTIVATED));
        tokens.deleteAllForUser(activated.id(), Tokens.SCOPE_ACTIVATION);
        return activated;
    }

    public IssuedToken authenticate(AuthenticationRequest request) {
        UserValidator.validateAuthentication(request);

        User user = users.findByEmail(request.email())
                .orElseThrow(InvalidCredentialsException::new);
        if (!passwordHasher.matches(request.password(), user.passwordHash())) {
            throw new InvalidCredentialsException();
        }

        return tokens.create(user.id(), AUTHENTICATION_TTL, Tokens.SCOPE_AUTHENTICATION);
    }

    private static void validatePlaintextToken(String token) {
        Validator v = new Validator();
        v.check(token != null && !token.isEmpty(), "token", "must present");
        v.check(Tokens.isValidPlaintext(token), "token", "length must be 26");
        v.throwIfInvalid();
    }
}
