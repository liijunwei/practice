package dev.example.redis;

import java.io.IOException;

public final class Main {
    private Main() {
    }

    public static void main(String[] args) {
        Config config;
        try {
            config = Config.parse(args);
        } catch (IllegalArgumentException error) {
            System.err.println(error.getMessage());
            System.err.println("usage: redis-server-demo [-aof PATH]");
            System.exit(2);
            return;
        }

        Server server = new Server("localhost", 6378);
        Thread shutdownHook = new Thread(server::close, "redis-shutdown");
        Runtime.getRuntime().addShutdownHook(shutdownHook);

        try {
            if (config.aofPath() != null) {
                server.enablePersistence(config.aofPath());
            }
            server.start();
            System.out.println("redis server started localhost:" + server.port());
            server.await();
        } catch (IOException error) {
            System.err.println("server failed: " + error.getMessage());
            System.exit(1);
        } catch (InterruptedException error) {
            Thread.currentThread().interrupt();
        } finally {
            server.close();
            try {
                Runtime.getRuntime().removeShutdownHook(shutdownHook);
            } catch (IllegalStateException ignored) {
                // The JVM is already shutting down.
            }
        }
    }
}
