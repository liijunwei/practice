package dev.example.greenlight.web;

import dev.example.greenlight.config.GreenlightProperties;
import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import org.springframework.core.Ordered;
import org.springframework.core.annotation.Order;
import org.springframework.http.MediaType;
import org.springframework.stereotype.Component;
import org.springframework.web.filter.OncePerRequestFilter;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicLong;

/**
 * Per-client-IP token bucket, equivalent to golang.org/x/time/rate in the Go
 * project. Buckets idle for more than three minutes are removed periodically.
 */
@Component
@Order(Ordered.HIGHEST_PRECEDENCE + 20)
public class RateLimitFilter extends OncePerRequestFilter {

    private static final long CLEANUP_INTERVAL_NANOS = Duration.ofMinutes(1).toNanos();
    private static final long IDLE_NANOS = Duration.ofMinutes(3).toNanos();

    private final GreenlightProperties.Limiter limiter;
    private final ConcurrentHashMap<String, Bucket> buckets = new ConcurrentHashMap<>();
    private final AtomicLong nextCleanupNanos =
            new AtomicLong(System.nanoTime() + CLEANUP_INTERVAL_NANOS);

    public RateLimitFilter(GreenlightProperties properties) {
        this.limiter = properties.getLimiter();
    }

    @Override
    protected void doFilterInternal(
            HttpServletRequest request,
            HttpServletResponse response,
            FilterChain filterChain) throws ServletException, IOException {
        if (!limiter.isEnabled()) {
            filterChain.doFilter(request, response);
            return;
        }

        String clientIp = request.getRemoteAddr();
        if (clientIp == null || clientIp.isEmpty()) {
            clientIp = "unknown";
        }
        long now = System.nanoTime();
        Bucket bucket = buckets.computeIfAbsent(clientIp,
                ignored -> new Bucket(now, limiter.getBurst()));
        if (!bucket.tryConsume(now, limiter.getRps(), limiter.getBurst())) {
            response.setStatus(429);
            response.setContentType(MediaType.APPLICATION_JSON_VALUE);
            response.setCharacterEncoding(StandardCharsets.UTF_8.name());
            response.getWriter().write("{\"error\":\"rate limit exceeded\"}\n");
            return;
        }

        cleanupIfNeeded(now);
        filterChain.doFilter(request, response);
    }

    private void cleanupIfNeeded(long now) {
        long next = nextCleanupNanos.get();
        if (now >= next && nextCleanupNanos.compareAndSet(next, now + CLEANUP_INTERVAL_NANOS)) {
            buckets.entrySet().removeIf(entry -> now - entry.getValue().lastSeenNanos() > IDLE_NANOS);
        }
    }

    private static final class Bucket {

        private double tokens;
        private long lastRefillNanos;
        private volatile long lastSeenNanos;

        private Bucket(long now, int burst) {
            this.tokens = Math.max(0, burst);
            this.lastRefillNanos = now;
            this.lastSeenNanos = now;
        }

        private synchronized boolean tryConsume(long now, double rps, int burst) {
            long elapsed = now - lastRefillNanos;
            if (elapsed > 0) {
                tokens = Math.min(Math.max(0, burst), tokens + elapsed / 1_000_000_000.0 * rps);
                lastRefillNanos = now;
            }
            lastSeenNanos = now;
            if (tokens >= 1.0) {
                tokens -= 1.0;
                return true;
            }
            return false;
        }

        private long lastSeenNanos() {
            return lastSeenNanos;
        }
    }
}
