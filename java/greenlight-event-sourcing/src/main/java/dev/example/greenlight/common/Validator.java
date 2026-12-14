package dev.example.greenlight.common;

import java.util.LinkedHashMap;
import java.util.Map;

/**
 * Small validation collector mirroring the Go greenlight validator: only the
 * first error for a field is retained.
 */
public final class Validator {

    private final Map<String, String> errors = new LinkedHashMap<>();

    public Validator check(boolean ok, String key, String message) {
        if (!ok) {
            errors.putIfAbsent(key, message);
        }
        return this;
    }

    public boolean valid() {
        return errors.isEmpty();
    }

    public Map<String, String> errors() {
        return Map.copyOf(errors);
    }

    public void throwIfInvalid() {
        if (!errors.isEmpty()) {
            throw new ValidationException(errors);
        }
    }
}
