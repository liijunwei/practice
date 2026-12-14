package dev.example.greenlight.auth;

import dev.example.greenlight.permissions.PermissionRepository;
import dev.example.greenlight.permissions.RequirePermission;
import dev.example.greenlight.users.UserStatus;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import org.springframework.core.annotation.AnnotatedElementUtils;
import org.springframework.stereotype.Component;
import org.springframework.web.method.HandlerMethod;
import org.springframework.web.servlet.HandlerInterceptor;

import java.util.Objects;

/**
 * Enforces {@link RequirePermission}: an authenticated, activated user with
 * the named permission is required. Methods without the annotation are open.
 */
@Component
public final class PermissionInterceptor implements HandlerInterceptor {

    private final PermissionRepository permissions;

    public PermissionInterceptor(PermissionRepository permissions) {
        this.permissions = Objects.requireNonNull(permissions, "permissions");
    }

    @Override
    public boolean preHandle(
            HttpServletRequest request, HttpServletResponse response, Object handler) {
        if (!(handler instanceof HandlerMethod handlerMethod)) {
            return true;
        }

        RequirePermission required = handlerMethod.getMethodAnnotation(RequirePermission.class);
        if (required == null) {
            required = AnnotatedElementUtils.findMergedAnnotation(
                    handlerMethod.getBeanType(), RequirePermission.class);
        }
        if (required == null) {
            return true;
        }

        CurrentUser user = AuthenticationInterceptor.currentUser(request);
        if (user == null) {
            throw new AuthenticationRequiredException();
        }
        if (user.status() != UserStatus.ACTIVATED) {
            throw new InactiveAccountException();
        }
        if (!permissions.findAllForUser(user.id()).contains(required.value())) {
            throw new NotPermittedException();
        }
        return true;
    }
}
