package dev.example.greenlight.web;

import dev.example.greenlight.config.GreenlightProperties;
import jakarta.servlet.FilterChain;
import org.junit.jupiter.api.Test;
import org.springframework.mock.web.MockHttpServletRequest;
import org.springframework.mock.web.MockHttpServletResponse;

import java.util.concurrent.atomic.AtomicInteger;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

class RateLimitFilterTest {

    @Test
    void rejectsRequestsBeyondBurst() throws Exception {
        GreenlightProperties properties = new GreenlightProperties();
        properties.getLimiter().setEnabled(true);
        properties.getLimiter().setRps(0.001);
        properties.getLimiter().setBurst(1);
        RateLimitFilter filter = new RateLimitFilter(properties);
        AtomicInteger chainCalls = new AtomicInteger();
        FilterChain chain = (request, response) -> chainCalls.incrementAndGet();

        MockHttpServletRequest first = request("10.0.0.1");
        MockHttpServletResponse firstResponse = new MockHttpServletResponse();
        filter.doFilter(first, firstResponse, chain);

        MockHttpServletRequest second = request("10.0.0.1");
        MockHttpServletResponse secondResponse = new MockHttpServletResponse();
        filter.doFilter(second, secondResponse, chain);

        assertEquals(1, chainCalls.get());
        assertEquals(429, secondResponse.getStatus());
        assertTrue(secondResponse.getContentAsString().contains("rate limit exceeded"));

        MockHttpServletRequest otherClient = request("10.0.0.2");
        filter.doFilter(otherClient, new MockHttpServletResponse(), chain);
        assertEquals(2, chainCalls.get());
    }

    @Test
    void disabledLimiterPassesEverythingThrough() throws Exception {
        GreenlightProperties properties = new GreenlightProperties();
        properties.getLimiter().setEnabled(false);
        RateLimitFilter filter = new RateLimitFilter(properties);
        AtomicInteger chainCalls = new AtomicInteger();
        FilterChain chain = (request, response) -> chainCalls.incrementAndGet();
        MockHttpServletRequest request = request("10.0.0.1");

        for (int i = 0; i < 10; i++) {
            filter.doFilter(request, new MockHttpServletResponse(), chain);
        }

        assertEquals(10, chainCalls.get());
    }

    private static MockHttpServletRequest request(String remoteAddress) {
        MockHttpServletRequest request = new MockHttpServletRequest("GET", "/v1/healthcheck");
        request.setRemoteAddr(remoteAddress);
        return request;
    }
}
