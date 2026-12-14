package dev.example.greenlight.auth;

import dev.example.greenlight.tokens.Tokens;
import dev.example.greenlight.users.User;
import dev.example.greenlight.users.UserRepository;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import org.springframework.http.HttpHeaders;
import org.springframework.stereotype.Component;
import org.springframework.web.servlet.HandlerInterceptor;

import java.util.Objects;

/**
 * Resolves {@code Authorization: Bearer <token>} into a request attribute.
 * Public endpoints continue without a user; malformed or unknown tokens fail
 * immediately, matching the Go middleware.
 */
@Component
public final class AuthenticationInterceptor implements HandlerInterceptor {

    public static final String CURRENT_USER_ATTRIBUTE =
            AuthenticationInterceptor.class.getName() + ".currentUser";

    private final UserRepository users;

    public AuthenticationInterceptor(UserRepository users) {
        this.users = Objects.requireNonNull(users, "users");
    }

    @Override
    public boolean preHandle(
            HttpServletRequest request, HttpServletResponse response, Object handler) {
        response.addHeader(HttpHeaders.VARY, HttpHeaders.AUTHORIZATION);
        request.removeAttribute(CURRENT_USER_ATTRIBUTE);

        String authorizationHeader = request.getHeader(HttpHeaders.AUTHORIZATION);
        if (authorizationHeader == null || authorizationHeader.isEmpty()) {
            return true;
        }

        String[] parts = authorizationHeader.split(" ", -1);
        if (parts.length != 2
                || !"Bearer".equals(parts[0])
                || !Tokens.isValidPlaintext(parts[1])) {
            throw new InvalidAuthenticationTokenException();
        }

        User user = users.findByToken(Tokens.SCOPE_AUTHENTICATION, parts[1])
                .orElseThrow(InvalidAuthenticationTokenException::new);
        request.setAttribute(CURRENT_USER_ATTRIBUTE, CurrentUser.from(user));
        return true;
    }

    public static CurrentUser currentUser(HttpServletRequest request) {
        return (CurrentUser) request.getAttribute(CURRENT_USER_ATTRIBUTE);
    }
}
