package dev.example.redis;

import java.io.BufferedInputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.channels.Channels;
import java.nio.channels.FileChannel;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.nio.file.StandardOpenOption;
import java.nio.file.attribute.PosixFilePermission;
import java.util.List;
import java.util.Set;

final class Aof implements Persistence, AutoCloseable {
    private final Path path;
    private FileChannel channel;
    private boolean closed;

    private Aof(Path path, FileChannel channel) {
        this.path = path;
        this.channel = channel;
    }

    static Aof open(Path path) throws IOException {
        return new Aof(path, openChannel(path));
    }

    @Override
    public synchronized void write(List<RespValue> command) throws IOException {
        ensureOpen();
        writeBytes(RespCodec.encode(RespValue.array(command)));
        channel.force(true);
    }

    public synchronized void read(ReplayConsumer consumer) throws IOException {
        ensureOpen();
        channel.position(0);
        RespCodec codec = new RespCodec(new BufferedInputStream(Channels.newInputStream(channel)));
        while (true) {
            try {
                consumer.accept(codec.read());
            } catch (EndOfStreamException end) {
                return;
            }
        }
    }

    @Override
    public synchronized void rewrite(List<RespValue> commands) throws IOException {
        ensureOpen();
        Path directory = path.toAbsolutePath().getParent();
        Path temp = Files.createTempFile(
                directory,
                "." + path.getFileName() + ".rewrite-",
                ".tmp");
        try {
            try (FileChannel output = FileChannel.open(
                    temp,
                    StandardOpenOption.WRITE,
                    StandardOpenOption.TRUNCATE_EXISTING)) {
                for (RespValue command : commands) {
                    writeFully(output, RespCodec.encode(command));
                }
                output.force(true);
            }
            setDefaultPermissions(temp);

            channel.close();
            try {
                moveIntoPlace(temp);
            } catch (IOException error) {
                reopenAfterFailedRewrite();
                throw new IOException("replace AOF", error);
            }

            try {
                channel = openChannel(path);
            } catch (IOException error) {
                throw new IOException("reopen rewritten AOF", error);
            }
        } finally {
            Files.deleteIfExists(temp);
        }
    }

    @Override
    public synchronized void close() throws IOException {
        if (closed) {
            return;
        }
        closed = true;
        IOException failure = null;
        try {
            channel.force(true);
        } catch (IOException error) {
            failure = error;
        }
        try {
            channel.close();
        } catch (IOException error) {
            if (failure == null) {
                failure = error;
            } else {
                failure.addSuppressed(error);
            }
        }
        if (failure != null) {
            throw failure;
        }
    }

    private void writeBytes(byte[] data) throws IOException {
        channel.position(channel.size());
        writeFully(channel, data);
    }

    private void reopenAfterFailedRewrite() {
        try {
            channel = openChannel(path);
        } catch (IOException ignored) {
            // The original exception is the useful failure; close still reports its own error.
        }
    }

    private void moveIntoPlace(Path temp) throws IOException {
        try {
            Files.move(
                    temp,
                    path,
                    StandardCopyOption.ATOMIC_MOVE,
                    StandardCopyOption.REPLACE_EXISTING);
        } catch (AtomicMoveNotSupportedException error) {
            Files.move(temp, path, StandardCopyOption.REPLACE_EXISTING);
        }
    }

    private void ensureOpen() throws IOException {
        if (closed) {
            throw new IOException("AOF is closed");
        }
    }

    private static FileChannel openChannel(Path path) throws IOException {
        return FileChannel.open(
                path,
                StandardOpenOption.CREATE,
                StandardOpenOption.READ,
                StandardOpenOption.WRITE);
    }

    private static void writeFully(FileChannel output, byte[] data) throws IOException {
        ByteBuffer buffer = ByteBuffer.wrap(data);
        while (buffer.hasRemaining()) {
            output.write(buffer);
        }
    }

    private static void setDefaultPermissions(Path path) {
        try {
            Files.setPosixFilePermissions(path, Set.of(
                    PosixFilePermission.OWNER_READ,
                    PosixFilePermission.OWNER_WRITE,
                    PosixFilePermission.GROUP_READ,
                    PosixFilePermission.OTHERS_READ));
        } catch (IOException | UnsupportedOperationException ignored) {
            // Non-POSIX filesystems keep their platform defaults.
        }
    }

    @FunctionalInterface
    interface ReplayConsumer {
        void accept(RespValue request) throws IOException;
    }
}

