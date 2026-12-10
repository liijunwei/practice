package dev.example.redis;

import java.nio.file.Path;

record Config(Path aofPath) {
    static final Path DEFAULT_AOF_PATH = Path.of("database.aof");

    static Config parse(String[] args) {
        Path aofPath = DEFAULT_AOF_PATH;
        for (int index = 0; index < args.length; index++) {
            String arg = args[index];
            if (arg.equals("-aof") || arg.equals("--aof")) {
                if (index + 1 >= args.length) {
                    throw new IllegalArgumentException("missing value for " + arg);
                }
                String value = args[++index];
                aofPath = value.isEmpty() ? null : Path.of(value);
            } else if (arg.startsWith("-aof=") || arg.startsWith("--aof=")) {
                String value = arg.substring(arg.indexOf('=') + 1);
                aofPath = value.isEmpty() ? null : Path.of(value);
            } else {
                throw new IllegalArgumentException("unknown argument: " + arg);
            }
        }
        return new Config(aofPath);
    }
}

