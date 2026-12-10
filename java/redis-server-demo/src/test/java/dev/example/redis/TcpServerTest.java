package dev.example.redis;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.OutputStream;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.List;
import org.junit.jupiter.api.Test;

class TcpServerTest {
    @Test
    void handlesCommandsInlineInputAndPipelines() throws Exception {
        try (Server server = new Server("127.0.0.1", 0)) {
            server.start();
            try (Socket socket = new Socket("127.0.0.1", server.port())) {
                RespCodec codec = new RespCodec(new BufferedInputStream(socket.getInputStream()));
                OutputStream output = socket.getOutputStream();

                send(output, "PING\r\n");
                assertEquals(RespValue.simple("PONG"), codec.read());

                send(output, "*2\r\n$4\r\nPING\r\n$5\r\nhello\r\n");
                assertEquals(RespValue.bulk("hello"), codec.read());

                send(output,
                        "*3\r\n$3\r\nSET\r\n$5\r\nadmin\r\n$5\r\nahmed\r\n"
                                + "*2\r\n$3\r\nGET\r\n$7\r\nmissing\r\n");
                assertEquals(RespValue.simple("OK"), codec.read());
                assertEquals(RespValue.nullValue(), codec.read());
            }
        }
    }

    @Test
    void negotiatesResp3AndAdaptsNullReplies() throws Exception {
        try (Server server = new Server("127.0.0.1", 0)) {
            server.start();
            try (Socket socket = new Socket("127.0.0.1", server.port())) {
                RespCodec codec = new RespCodec(new BufferedInputStream(socket.getInputStream()));
                OutputStream output = socket.getOutputStream();

                send(output, command("HELLO", "3"));
                RespValue hello = codec.read();
                assertEquals(RespValue.AggregateKind.MAP,
                        ((RespValue.Aggregate) hello.body()).kind());

                send(output, command("GET", "missing"));
                assertEquals(
                        new RespValue(new RespValue.NullValue(RespValue.NullKind.RESP3)),
                        codec.read());

                send(output, command("HELLO", "2"));
                assertTrue(codec.read().body() instanceof RespValue.Aggregate);
                send(output, command("GET", "missing"));
                assertEquals(
                        new RespValue(new RespValue.NullValue(RespValue.NullKind.BULK)),
                        codec.read());
            }
        }
    }

    @Test
    void rejectsEmptyFramedCommandWithoutClosingConnection() throws Exception {
        try (Server server = new Server("127.0.0.1", 0)) {
            server.start();
            try (Socket socket = new Socket("127.0.0.1", server.port())) {
                RespCodec codec = new RespCodec(new BufferedInputStream(socket.getInputStream()));
                OutputStream output = socket.getOutputStream();

                send(output, "*0\r\n");
                assertEquals(RespValue.error("ERR empty command"), codec.read());
                send(output, "PING\r\n");
                assertEquals(RespValue.simple("PONG"), codec.read());
            }
        }
    }

    @Test
    void closesActiveConnectionsDuringServerShutdown() throws Exception {
        Server server = new Server("127.0.0.1", 0);
        server.start();
        Socket socket = new Socket("127.0.0.1", server.port());

        try (socket) {
            Thread.sleep(20);
            server.close();
            assertEquals(-1, socket.getInputStream().read());
        }
    }

    private static void send(OutputStream output, String data) throws Exception {
        output.write(data.getBytes(StandardCharsets.ISO_8859_1));
        output.flush();
    }

    private static String command(String... args) throws Exception {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        output.write(("*" + args.length + "\r\n").getBytes(StandardCharsets.ISO_8859_1));
        for (String arg : args) {
            byte[] data = arg.getBytes(StandardCharsets.ISO_8859_1);
            output.write(("$" + data.length + "\r\n").getBytes(StandardCharsets.ISO_8859_1));
            output.write(data);
            output.write("\r\n".getBytes(StandardCharsets.ISO_8859_1));
        }
        return output.toString(StandardCharsets.ISO_8859_1);
    }
}
