package dev.example.redis;

import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.SocketException;
import java.nio.file.Path;
import java.time.DateTimeException;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

final class Server implements AutoCloseable {
    private final String host;
    private final int configuredPort;
    private final Store store;
    private final Object writeLock = new Object();
    private final Object lifecycleLock = new Object();
    private final Set<Socket> connections = ConcurrentHashMap.newKeySet();
    private final ExecutorService workers = Executors.newCachedThreadPool();
    private Persistence persistence;
    private Aof aof;
    private final Map<String, CommandHandler> handlers;
    private volatile ServerSocket listener;
    private volatile Thread acceptThread;
    private volatile IOException acceptFailure;
    private volatile boolean closed;

    Server() {
        this("", 0);
    }

    Server(String host, int port) {
        this.host = host;
        this.configuredPort = port;
        this.store = new Store();
        this.handlers = createHandlers();
    }

    void enablePersistence(Path path) throws IOException {
        Aof opened = Aof.open(path);
        try {
            opened.read(this::applyRequest);
        } catch (IOException error) {
            try {
                opened.close();
            } catch (IOException closeError) {
                error.addSuppressed(closeError);
            }
            throw error;
        }
        if (closed) {
            opened.close();
            throw new IOException("server is closed");
        }
        this.aof = opened;
        setPersistence(opened);
    }

    void start() throws IOException {
        synchronized (lifecycleLock) {
            if (closed) {
                throw new IOException("server is closed");
            }
            if (listener != null) {
                throw new IllegalStateException("server already started");
            }
            ServerSocket socket = new ServerSocket();
            try {
                socket.bind(new InetSocketAddress(host, configuredPort));
            } catch (IOException error) {
                socket.close();
                throw error;
            }
            listener = socket;
            acceptThread = new Thread(this::acceptLoop, "redis-accept");
            acceptThread.start();
        }
    }

    void serve() throws IOException, InterruptedException {
        start();
        await();
    }

    void await() throws IOException, InterruptedException {
        Thread thread = acceptThread;
        if (thread == null) {
            throw new IllegalStateException("server has not started");
        }
        thread.join();
        if (acceptFailure != null) {
            throw acceptFailure;
        }
    }

    int port() {
        ServerSocket socket = listener;
        return socket == null ? configuredPort : socket.getLocalPort();
    }

    @Override
    public void close() {
        synchronized (lifecycleLock) {
            if (closed) {
                return;
            }
            closed = true;
            closeQuietly(listener);
            for (Socket connection : connections) {
                closeQuietly(connection);
            }
        }

        workers.shutdown();
        try {
            if (!workers.awaitTermination(5, TimeUnit.SECONDS)) {
                workers.shutdownNow();
            }
        } catch (InterruptedException error) {
            workers.shutdownNow();
            Thread.currentThread().interrupt();
        }

        Thread thread = acceptThread;
        if (thread != null && thread != Thread.currentThread()) {
            try {
                thread.join(1000);
            } catch (InterruptedException error) {
                Thread.currentThread().interrupt();
            }
        }
        if (aof != null) {
            try {
                aof.close();
            } catch (IOException error) {
                System.err.println("failed to close AOF: " + error.getMessage());
            }
        }
    }

    RespValue executeCommand(
            List<RespValue> args,
            boolean persist,
            ConnectionState connection
    ) {
        Optional<String> parsed = parseCommand(args);
        if (parsed.isEmpty()) {
            return RespValue.error("ERR invalid command");
        }
        CommandHandler handler = handlers.get(parsed.get());
        if (handler == null) {
            return RespValue.error("ERR unknown command");
        }
        return handler.handle(this, connection, new CommandContext(args, persist));
    }

    void setPersistence(Persistence persistence) {
        this.persistence = persistence;
    }

    void applyRequest(RespValue request) throws IOException {
        String command = validateReplayRequest(request);
        RespValue reply = executeCommand(
                ((RespValue.Aggregate) request.body()).items(),
                false,
                new ConnectionState());
        if (reply.isError()) {
            throw new IOException("invalid " + command + " command in AOF: " + reply.errorText());
        }
    }

    static String validateReplayRequest(RespValue request) throws IOException {
        if (!(request.body() instanceof RespValue.Aggregate aggregate)
                || aggregate.kind() != RespValue.AggregateKind.ARRAY
                || aggregate.items().isEmpty()
                || !aggregate.items().get(0).isBulk()) {
            throw new IOException("invalid request in AOF");
        }
        String command = aggregate.items().get(0).bulkData().toUpperCase(Locale.ROOT);
        if (!List.of("SET", "HSET", "DEL", "PEXPIREAT").contains(command)) {
            throw new IOException("unsupported command \"" + command + "\" in AOF");
        }
        return command;
    }

    static Optional<String> parseCommand(List<RespValue> args) {
        if (args.isEmpty() || !args.get(0).isBulk()) {
            return Optional.empty();
        }
        return Optional.of(args.get(0).bulkData().toUpperCase(Locale.ROOT));
    }

    static boolean hasBulkArguments(List<RespValue> args, int count) {
        if (args.size() != count) {
            return false;
        }
        for (RespValue arg : args) {
            if (!arg.isBulk()) {
                return false;
            }
        }
        return true;
    }

    static RespValue helloReply(int version) {
        List<RespValue> fields = List.of(
                RespValue.bulk("server"),
                RespValue.bulk("redis-server-demo"),
                RespValue.bulk("version"),
                RespValue.bulk("0.1.0"),
                RespValue.bulk("proto"),
                RespValue.integer(version),
                RespValue.bulk("id"),
                RespValue.integer(1),
                RespValue.bulk("mode"),
                RespValue.bulk("standalone"),
                RespValue.bulk("role"),
                RespValue.bulk("master"),
                RespValue.bulk("modules"),
                RespValue.array(List.of()));
        RespValue.AggregateKind kind = version == 3
                ? RespValue.AggregateKind.MAP
                : RespValue.AggregateKind.ARRAY;
        return new RespValue(new RespValue.Aggregate(kind, fields, false));
    }

    static RespValue bulkArrayReply(List<String> values) {
        return RespValue.array(values.stream().map(RespValue::bulk).toList());
    }

    static RespValue wrongTypeReply() {
        return RespValue.error(
                "WRONGTYPE Operation against a key holding the wrong kind of value");
    }

    static List<RespValue> bulkCommand(String... args) {
        List<RespValue> items = new ArrayList<>(args.length);
        for (String arg : args) {
            items.add(RespValue.bulk(arg));
        }
        return items;
    }

    static RespValue commandArray(String... args) {
        return RespValue.array(bulkCommand(args));
    }

    static List<RespValue> buildAofCommands(Store.Snapshot snapshot) {
        List<RespValue> commands = new ArrayList<>();
        snapshot.stringValues().keySet().stream().sorted().forEach(key ->
                commands.add(commandArray("SET", key, snapshot.stringValues().get(key))));
        snapshot.hashes().keySet().stream().sorted().forEach(hash -> {
            Map<String, String> fields = snapshot.hashes().get(hash);
            fields.keySet().stream().sorted().forEach(field ->
                    commands.add(commandArray("HSET", hash, field, fields.get(field))));
        });
        snapshot.expirations().keySet().stream().sorted().forEach(key ->
                commands.add(commandArray(
                        "PEXPIREAT",
                        key,
                        Long.toString(snapshot.expirations().get(key).toEpochMilli()))));
        return commands;
    }

    private RespValue persistAndMutate(
            CommandContext context,
            Runnable mutation
    ) {
        synchronized (writeLock) {
            try {
                persist(context.args(), context.persist());
            } catch (IOException error) {
                return RespValue.error("ERR persistence failed");
            }
            mutation.run();
            return null;
        }
    }

    private void persist(List<RespValue> args, boolean enabled) throws IOException {
        if (enabled && persistence != null) {
            persistence.write(args);
        }
    }

    private void acceptLoop() {
        try {
            while (!closed) {
                Socket connection = listener.accept();
                connections.add(connection);
                workers.submit(() -> handleConnection(connection));
            }
        } catch (SocketException error) {
            if (!closed) {
                acceptFailure = error;
            }
        } catch (IOException error) {
            if (!closed) {
                acceptFailure = error;
            }
        }
    }

    private void handleConnection(Socket socket) {
        try (socket;
             BufferedOutputStream output = new BufferedOutputStream(socket.getOutputStream())) {
            RespCodec codec = new RespCodec(new BufferedInputStream(socket.getInputStream()));
            ConnectionState connection = new ConnectionState();
            while (!closed) {
                RespValue request;
                try {
                    request = codec.readRequest();
                } catch (EndOfStreamException end) {
                    return;
                }

                List<RespValue> args = ((RespValue.Aggregate) request.body()).items();
                RespValue reply;
                if (args.isEmpty()) {
                    reply = RespValue.error("ERR empty command");
                } else {
                    reply = executeCommand(args, true, connection);
                }
                RespCodec.write(output, adaptReply(reply, connection.protocolVersion));
                output.flush();
            }
        } catch (SocketException error) {
            if (!closed) {
                System.err.println("failed to handle connection: " + error.getMessage());
            }
        } catch (IOException error) {
            if (!closed) {
                System.err.println("failed to handle connection: " + error.getMessage());
            }
        } finally {
            connections.remove(socket);
        }
    }

    static RespValue adaptReply(RespValue reply, int protocolVersion) {
        List<RespValue> attributes = reply.attributes().stream()
                .map(attribute -> adaptReply(attribute, protocolVersion))
                .toList();
        RespValue.Body body = switch (reply.body()) {
            case RespValue.NullValue ignored when protocolVersion == 3 ->
                    new RespValue.NullValue(RespValue.NullKind.RESP3);
            case RespValue.Aggregate aggregate -> new RespValue.Aggregate(
                    aggregate.kind(),
                    aggregate.items().stream()
                            .map(item -> adaptReply(item, protocolVersion))
                            .toList(),
                    aggregate.streamed());
            default -> reply.body();
        };
        return new RespValue(attributes, body);
    }

    private static void closeQuietly(AutoCloseable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (Exception ignored) {
            // Closing is best-effort during shutdown.
        }
    }

    private static RespValue handlePing(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        List<RespValue> args = context.args();
        if (args.size() > 2) {
            return RespValue.error("ERR wrong number of arguments for 'ping' command");
        }
        if (args.size() == 2) {
            if (!args.get(1).isBulk()) {
                return RespValue.error("ERR invalid argument");
            }
            return RespValue.bulk(args.get(1).bulkData());
        }
        return RespValue.simple("PONG");
    }

    private static RespValue handleSet(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 3)) {
            return RespValue.error("ERR wrong number of arguments for 'set' command");
        }
        RespValue error = server.persistAndMutate(context, () -> {
            server.store.set(context.args().get(1).bulkData(), context.args().get(2).bulkData());
        });
        return error != null ? error : RespValue.simple("OK");
    }

    private static RespValue handleGet(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 2)) {
            return RespValue.error("ERR wrong number of arguments for 'get' command");
        }
        try {
            return server.store.get(context.args().get(1).bulkData())
                    .map(RespValue::bulk)
                    .orElseGet(RespValue::nullValue);
        } catch (Store.WrongTypeException error) {
            return wrongTypeReply();
        }
    }

    private static RespValue handleDel(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (context.args().size() < 2 || !hasBulkArguments(context.args(), context.args().size())) {
            return RespValue.error("ERR wrong number of arguments for 'del' command");
        }
        List<String> keys = bulkStrings(context.args().subList(1, context.args().size()));
        synchronized (server.writeLock) {
            Instant now = Instant.now();
            if (context.persist() && server.store.exists(keys, now) > 0) {
                try {
                    server.persist(context.args(), true);
                } catch (IOException error) {
                    return RespValue.error("ERR persistence failed");
                }
            }
            return RespValue.integer(server.store.del(keys));
        }
    }

    private static RespValue handleExists(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (context.args().size() < 2 || !hasBulkArguments(context.args(), context.args().size())) {
            return RespValue.error("ERR wrong number of arguments for 'exists' command");
        }
        return RespValue.integer(server.store.exists(
                bulkStrings(context.args().subList(1, context.args().size())),
                Instant.now()));
    }

    private static RespValue handleTtl(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 2)) {
            return RespValue.error("ERR wrong number of arguments for 'ttl' command");
        }
        Instant now = Instant.now();
        Store.Ttl ttl = server.store.ttl(context.args().get(1).bulkData(), now);
        if (!ttl.exists()) {
            return RespValue.integer(-2);
        }
        if (ttl.expiresAt().isEmpty()) {
            return RespValue.integer(-1);
        }
        return RespValue.integer(ttlSeconds(Duration.between(now, ttl.expiresAt().orElseThrow())));
    }

    private static RespValue handleExpire(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 3)) {
            return RespValue.error("ERR wrong number of arguments for 'expire' command");
        }
        long seconds;
        try {
            seconds = Long.parseLong(context.args().get(2).bulkData());
        } catch (NumberFormatException error) {
            return RespValue.error("ERR invalid expire time");
        }
        Instant now = Instant.now();
        Optional<Instant> expiresAt = expirationTime(now, seconds);
        if (expiresAt.isEmpty()) {
            return RespValue.error("ERR invalid expire time");
        }
        List<RespValue> persist = bulkCommand(
                "PEXPIREAT",
                context.args().get(1).bulkData(),
                Long.toString(expiresAt.orElseThrow().toEpochMilli()));
        return setKeyExpiration(
                server,
                context,
                context.args().get(1).bulkData(),
                expiresAt.orElseThrow(),
                persist);
    }

    private static RespValue handlePExpireAt(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 3)) {
            return RespValue.error("ERR wrong number of arguments for 'pexpireat' command");
        }
        long milliseconds;
        try {
            milliseconds = Long.parseLong(context.args().get(2).bulkData());
        } catch (NumberFormatException error) {
            return RespValue.error("ERR invalid expire time");
        }
        Instant expiresAt;
        try {
            expiresAt = Instant.ofEpochMilli(milliseconds);
        } catch (DateTimeException error) {
            return RespValue.error("ERR invalid expire time");
        }
        return setKeyExpiration(
                server,
                context,
                context.args().get(1).bulkData(),
                expiresAt,
                context.args());
    }

    private static RespValue setKeyExpiration(
            Server server,
            CommandContext context,
            String key,
            Instant expiresAt,
            List<RespValue> persistCommand
    ) {
        synchronized (server.writeLock) {
            Instant now = Instant.now();
            if (!server.store.ttl(key, now).exists()) {
                return RespValue.integer(0);
            }
            if (context.persist()) {
                try {
                    server.persist(persistCommand, true);
                } catch (IOException error) {
                    return RespValue.error("ERR persistence failed");
                }
            }
            server.store.expireAt(key, expiresAt, now);
            return RespValue.integer(1);
        }
    }

    static Optional<Instant> expirationTime(Instant now, long seconds) {
        if (seconds <= 0) {
            return Optional.of(now);
        }
        if (seconds > Long.MAX_VALUE / 1_000_000_000L) {
            return Optional.empty();
        }
        try {
            return Optional.of(now.plusSeconds(seconds));
        } catch (DateTimeException | ArithmeticException error) {
            return Optional.empty();
        }
    }

    static long ttlSeconds(Duration remaining) {
        if (remaining.isZero() || remaining.isNegative()) {
            return 0;
        }
        long milliseconds = remaining.toMillis();
        long seconds = milliseconds / 1000;
        if (milliseconds % 1000 >= 500) {
            seconds++;
        }
        return seconds;
    }

    private static RespValue handleHSet(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 4)) {
            return RespValue.error("ERR wrong number of arguments for 'hset' command");
        }
        synchronized (server.writeLock) {
            try {
                server.store.checkHash(context.args().get(1).bulkData());
                server.persist(context.args(), context.persist());
                boolean added = server.store.hset(
                        context.args().get(1).bulkData(),
                        context.args().get(2).bulkData(),
                        context.args().get(3).bulkData());
                return RespValue.integer(added ? 1 : 0);
            } catch (Store.WrongTypeException error) {
                return wrongTypeReply();
            } catch (IOException error) {
                return RespValue.error("ERR persistence failed");
            }
        }
    }

    private static RespValue handleHGet(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 3)) {
            return RespValue.error("ERR wrong number of arguments for 'hget' command");
        }
        try {
            return server.store.hget(
                            context.args().get(1).bulkData(),
                            context.args().get(2).bulkData())
                    .map(RespValue::bulk)
                    .orElseGet(RespValue::nullValue);
        } catch (Store.WrongTypeException error) {
            return wrongTypeReply();
        }
    }

    private static RespValue handleHGetAll(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 2)) {
            return RespValue.error("ERR wrong number of arguments for 'hgetall' command");
        }
        try {
            return bulkArrayReply(server.store.hgetall(context.args().get(1).bulkData()));
        } catch (Store.WrongTypeException error) {
            return wrongTypeReply();
        }
    }

    private static RespValue handleHello(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (context.args().size() > 2) {
            return RespValue.error("ERR wrong number of arguments for 'hello' command");
        }
        int version = connection.protocolVersion;
        if (context.args().size() == 2) {
            if (!context.args().get(1).isBulk()) {
                return RespValue.error("ERR invalid protocol version");
            }
            try {
                version = Integer.parseInt(context.args().get(1).bulkData());
            } catch (NumberFormatException error) {
                return RespValue.error("NOPROTO unsupported protocol version");
            }
            if (version != 2 && version != 3) {
                return RespValue.error("NOPROTO unsupported protocol version");
            }
        }
        connection.protocolVersion = version;
        return helloReply(version);
    }

    private static RespValue handleBGRewriteAOF(
            Server server,
            ConnectionState connection,
            CommandContext context
    ) {
        if (!hasBulkArguments(context.args(), 1)) {
            return RespValue.error("ERR wrong number of arguments for 'bgrewriteaof' command");
        }
        if (server.persistence == null) {
            return RespValue.error("ERR persistence disabled");
        }
        synchronized (server.writeLock) {
            try {
                server.persistence.rewrite(buildAofCommands(server.store.snapshot(Instant.now())));
                return RespValue.simple("OK");
            } catch (IOException error) {
                return RespValue.error("ERR AOF rewrite failed");
            }
        }
    }

    private static List<String> bulkStrings(List<RespValue> values) {
        return values.stream().map(RespValue::bulkData).toList();
    }

    private static Map<String, CommandHandler> createHandlers() {
        Map<String, CommandHandler> handlers = new HashMap<>();
        handlers.put("PING", Server::handlePing);
        handlers.put("SET", Server::handleSet);
        handlers.put("GET", Server::handleGet);
        handlers.put("DEL", Server::handleDel);
        handlers.put("EXISTS", Server::handleExists);
        handlers.put("EXPIRE", Server::handleExpire);
        handlers.put("PEXPIREAT", Server::handlePExpireAt);
        handlers.put("TTL", Server::handleTtl);
        handlers.put("HSET", Server::handleHSet);
        handlers.put("HGET", Server::handleHGet);
        handlers.put("HGETALL", Server::handleHGetAll);
        handlers.put("HELLO", Server::handleHello);
        handlers.put("BGREWRITEAOF", Server::handleBGRewriteAOF);
        return Map.copyOf(handlers);
    }

    private record CommandContext(List<RespValue> args, boolean persist) {
    }

    @FunctionalInterface
    private interface CommandHandler {
        RespValue handle(Server server, ConnectionState connection, CommandContext context);
    }
}
