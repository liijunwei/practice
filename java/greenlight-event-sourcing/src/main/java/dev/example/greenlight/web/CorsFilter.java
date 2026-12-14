package dev.example.greenlight.web;

import dev.example.greenlight.config.GreenlightProperties;
import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import org.springframework.core.Ordered;
import org.springframework.core.annotation.Order;
import org.springframework.http.HttpHeaders;
import org.springframework.stereotype.Component;
import org.springframework.web.filter.OncePerRequestFilter;

import java.io.IOException;
import java.util.Set;

/**
 * CORS handling matching the Go middleware: only trusted origins receive the
 * allow-origin header, and a trusted preflight request terminates with 200.
 */
@Component
@Order(Ordered.HIGHEST_PRECEDENCE + 10)
public class CorsFilter extends OncePerRequestFilter {

    private static final String ALLOWED_METHODS = "GET, POST, OPTIONS, PUT, PATCH, DELETE";
    private static final String ALLOWED_HEADERS = "Authorization, Content-Type";

    private final Set<String> trustedOrigins;

    public CorsFilter(GreenlightProperties properties) {
        this.trustedOrigins = Set.copyOf(properties.getCors().getTrustedOrigins());
    }

    @Override
    protected void doFilterInternal(
            HttpServletRequest request,
            HttpServletResponse response,
            FilterChain filterChain) throws ServletException, IOException {
        response.addHeader(HttpHeaders.VARY, HttpHeaders.ORIGIN);
        response.addHeader(HttpHeaders.VARY, "Access-Control-Request-Method");

        String origin = request.getHeader(HttpHeaders.ORIGIN);
        boolean trusted = origin != null && !origin.isEmpty() && trustedOrigins.contains(origin);
        if (trusted) {
            response.setHeader(HttpHeaders.ACCESS_CONTROL_ALLOW_ORIGIN, origin);
            if (isPreflightRequest(request)) {
                response.setHeader(HttpHeaders.ACCESS_CONTROL_ALLOW_METHODS, ALLOWED_METHODS);
                response.setHeader(HttpHeaders.ACCESS_CONTROL_ALLOW_HEADERS, ALLOWED_HEADERS);
                response.setStatus(HttpServletResponse.SC_OK);
                return;
            }
        }
        filterChain.doFilter(request, response);
    }

    private static boolean isPreflightRequest(HttpServletRequest request) {
        return "OPTIONS".equals(request.getMethod())
                && request.getHeader("Access-Control-Request-Method") != null;
    }
}
