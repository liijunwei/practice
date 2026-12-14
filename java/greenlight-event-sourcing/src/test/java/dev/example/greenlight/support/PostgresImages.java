package dev.example.greenlight.support;

/**
 * Test image is configurable so CI can use a cached/mirrored PostgreSQL image.
 * Defaults to postgres:17, matching the docker-compose development database.
 */
public final class PostgresImages {

    private PostgresImages() {
    }

    public static String get() {
        String value = System.getProperty("test.postgres.image");
        if (value == null || value.isBlank()) {
            value = System.getenv("TEST_POSTGRES_IMAGE");
        }
        if (value == null || value.isBlank()) {
            value = "postgres:17";
        }
        return value;
    }
}
