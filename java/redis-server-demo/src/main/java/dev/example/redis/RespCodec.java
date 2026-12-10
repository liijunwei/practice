package dev.example.redis;

import static dev.example.redis.RespValue.AggregateKind.ARRAY;
import static dev.example.redis.RespValue.AggregateKind.MAP;
import static dev.example.redis.RespValue.AggregateKind.PUSH;
import static dev.example.redis.RespValue.AggregateKind.SET;
import static dev.example.redis.RespValue.NullKind.BULK;
import static dev.example.redis.RespValue.NullKind.RESP3;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.EOFException;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PushbackInputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Objects;

/**
 * RESP2 and RESP3 codec. Protocol strings are mapped one byte per char so values
 * remain byte-for-byte reversible, including arbitrary binary payloads.
 */
final class RespCodec {
    private static final int TYPE_STRING = '+';
    private static final int TYPE_ERROR = '-';
    private static final int TYPE_INTEGER = ':';
    private static final int TYPE_BULK = '$';
    private static final int TYPE_ARRAY = '*';
    private static final int TYPE_NULL = '_';
    private static final int TYPE_BOOLEAN = '#';
    private static final int TYPE_DOUBLE = ',';
    private static final int TYPE_BIG_NUMBER = '(';
    private static final int TYPE_BULK_ERROR = '!';
    private static final int TYPE_VERBATIM = '=';
    private static final int TYPE_MAP = '%';
    private static final int TYPE_ATTRIBUTE = '|';
    private static final int TYPE_SET = '~';
    private static final int TYPE_PUSH = '>';
    private static final int TYPE_CHUNK = ';';
    private static final int TYPE_END = '.';
    private static final int MAX_LINE_BYTES = 64 * 1024;

    private final PushbackInputStream input;

    RespCodec(InputStream input) {
        this.input = new PushbackInputStream(Objects.requireNonNull(input, "input"), 1);
    }

    static RespValue decode(String wire) throws IOException {
        return new RespCodec(new ByteArrayInputStream(
                wire.getBytes(StandardCharsets.ISO_8859_1))).read();
    }

    static byte[] encode(RespValue value) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        output.writeBytes(encodeValue(value));
        return output.toByteArray();
    }

    static void write(OutputStream output, RespValue value) throws IOException {
        output.write(encode(value));
    }

    RespValue read() throws IOException {
        int type = readRequiredByte();
        return switch (type) {
            case TYPE_STRING -> new RespValue(new RespValue.Simple(readTextLine()));
            case TYPE_ERROR -> new RespValue(new RespValue.Error(readTextLine()));
            case TYPE_INTEGER -> readInteger();
            case TYPE_BULK -> readBulk();
            case TYPE_ARRAY -> readAggregate(ARRAY, true, true);
            case TYPE_NULL -> readNull();
            case TYPE_BOOLEAN -> readBoolean();
            case TYPE_DOUBLE -> readDouble();
            case TYPE_BIG_NUMBER -> readBigNumber();
            case TYPE_BULK_ERROR -> readBulkError();
            case TYPE_VERBATIM -> readVerbatim();
            case TYPE_MAP -> readAggregate(MAP, true, false);
            case TYPE_ATTRIBUTE -> readAttributed();
            case TYPE_SET -> readAggregate(SET, true, false);
            case TYPE_PUSH -> readAggregate(PUSH, false, false);
            default -> throw protocolError("unknown RESP type " + printable(type));
        };
    }

    RespValue readRequest() throws IOException {
        while (true) {
            int first = readRequiredByte();
            if (first == TYPE_ARRAY) {
                input.unread(first);
                return read();
            }

            byte[] line = readLine(first);
            List<String> arguments = splitInlineCommand(line);
            if (arguments.isEmpty()) {
                continue;
            }
            List<RespValue> items = arguments.stream()
                    .map(RespValue::bulk)
                    .toList();
            return RespValue.array(items);
        }
    }

    static List<String> splitInlineCommand(byte[] line) throws IOException {
        List<String> arguments = new ArrayList<>();
        ByteArrayOutputStream current = new ByteArrayOutputStream();
        int quote = 0;
        boolean started = false;

        for (int index = 0; index < line.length; index++) {
            int ch = Byte.toUnsignedInt(line[index]);
            if (quote != 0) {
                if (ch == '\\') {
                    Escape escape = readInlineEscape(line, index);
                    current.write(escape.value());
                    index = escape.lastIndex();
                } else if (ch == quote) {
                    quote = 0;
                } else {
                    current.write(ch);
                }
                continue;
            }

            if (ch == ' ' || ch == '\t') {
                if (started) {
                    arguments.add(current.toString(StandardCharsets.ISO_8859_1));
                    current.reset();
                    started = false;
                }
            } else if (ch == '\\') {
                Escape escape = readInlineEscape(line, index);
                current.write(escape.value());
                started = true;
                index = escape.lastIndex();
            } else if (ch == '"' || ch == '\'') {
                if (!started) {
                    quote = ch;
                    started = true;
                } else {
                    current.write(ch);
                }
            } else {
                current.write(ch);
                started = true;
            }
        }

        if (quote != 0) {
            throw protocolError("unterminated quote in inline command");
        }
        if (started) {
            arguments.add(current.toString(StandardCharsets.ISO_8859_1));
        }
        return arguments;
    }

    private static Escape readInlineEscape(byte[] line, int index) throws IOException {
        if (index + 1 >= line.length) {
            throw protocolError("unfinished inline escape");
        }
        int next = Byte.toUnsignedInt(line[index + 1]);
        return switch (next) {
            case 'n' -> new Escape('\n', index + 1);
            case 'r' -> new Escape('\r', index + 1);
            case 't' -> new Escape('\t', index + 1);
            case 'b' -> new Escape('\b', index + 1);
            case 'a' -> new Escape('\u0007', index + 1);
            case 'x' -> {
                if (index + 3 >= line.length) {
                    throw protocolError("unfinished hexadecimal escape");
                }
                int high = hexValue(line[index + 2]);
                int low = hexValue(line[index + 3]);
                if (high < 0 || low < 0) {
                    throw protocolError("invalid hexadecimal escape");
                }
                yield new Escape((high << 4) | low, index + 3);
            }
            default -> new Escape(next, index + 1);
        };
    }

    private static int hexValue(byte value) {
        int ch = Byte.toUnsignedInt(value);
        if (ch >= '0' && ch <= '9') {
            return ch - '0';
        }
        if (ch >= 'a' && ch <= 'f') {
            return ch - 'a' + 10;
        }
        if (ch >= 'A' && ch <= 'F') {
            return ch - 'A' + 10;
        }
        return -1;
    }

    private RespValue readInteger() throws IOException {
        String line = readTextLine();
        if (!validSignedDigits(line)) {
            throw protocolError("invalid integer " + quote(line));
        }
        try {
            return RespValue.integer(Long.parseLong(line));
        } catch (NumberFormatException error) {
            throw protocolError("invalid integer " + quote(line));
        }
    }

    private RespValue readBoolean() throws IOException {
        String line = readTextLine();
        return switch (line) {
            case "t" -> new RespValue(new RespValue.BooleanValue(true));
            case "f" -> new RespValue(new RespValue.BooleanValue(false));
            default -> throw protocolError("invalid boolean " + quote(line));
        };
    }

    private RespValue readDouble() throws IOException {
        String line = readTextLine();
        double value;
        try {
            value = parseDouble(line);
        } catch (IllegalArgumentException error) {
            throw protocolError("invalid double " + quote(line));
        }
        return new RespValue(new RespValue.DoubleValue(value));
    }

    private RespValue readBigNumber() throws IOException {
        String line = readTextLine();
        if (!validSignedDigits(line)) {
            throw protocolError("invalid big number " + quote(line));
        }
        return new RespValue(new RespValue.BigNumber(line));
    }

    private RespValue readNull() throws IOException {
        String line = readTextLine();
        if (!line.isEmpty()) {
            throw protocolError("invalid null");
        }
        return new RespValue(new RespValue.NullValue(RESP3));
    }

    private RespValue readBulk() throws IOException {
        Length length = readLength(true, true);
        if (length.nullValue()) {
            return new RespValue(new RespValue.NullValue(BULK));
        }
        if (length.streamed()) {
            return new RespValue(new RespValue.Bulk(readStreamedString(), true));
        }
        return RespValue.bulk(readString(length.value()));
    }

    private RespValue readBulkError() throws IOException {
        Length length = readLength(false, false);
        return new RespValue(new RespValue.BulkError(readString(length.value())));
    }

    private RespValue readVerbatim() throws IOException {
        Length length = readLength(false, false);
        String data = readString(length.value());
        if (data.length() < 4 || data.charAt(3) != ':') {
            throw protocolError("invalid verbatim string");
        }
        return new RespValue(new RespValue.Verbatim(data.substring(0, 3), data.substring(4)));
    }

    private RespValue readAggregate(
            RespValue.AggregateKind kind,
            boolean allowStreamed,
            boolean allowNull
    ) throws IOException {
        Length length = readLength(allowNull, allowStreamed);
        if (length.nullValue()) {
            return new RespValue(new RespValue.NullValue(RespValue.NullKind.ARRAY));
        }

        List<RespValue> items = new ArrayList<>();
        if (length.streamed()) {
            while (true) {
                int next = readRequiredByte();
                if (next == TYPE_END) {
                    if (!readTextLine().isEmpty()) {
                        throw protocolError("invalid aggregate terminator");
                    }
                    break;
                }
                input.unread(next);
                items.add(read());
            }
        } else {
            long itemCount = kind == MAP ? pairItemCount(length.value()) : length.value();
            if (itemCount > Integer.MAX_VALUE) {
                throw protocolError("aggregate length is too large");
            }
            for (long index = 0; index < itemCount; index++) {
                items.add(read());
            }
        }

        if (kind == MAP && items.size() % 2 != 0) {
            throw protocolError("map has an odd number of elements");
        }
        if (kind == PUSH && (items.isEmpty() || !isStringValue(items.get(0)))) {
            throw protocolError("push must start with a string");
        }
        return new RespValue(new RespValue.Aggregate(kind, items, length.streamed()));
    }

    private RespValue readAttributed() throws IOException {
        Length length = readLength(false, false);
        long itemCount = pairItemCount(length.value());
        if (itemCount > Integer.MAX_VALUE) {
            throw protocolError("attribute length is too large");
        }
        List<RespValue> attributes = new ArrayList<>();
        for (long index = 0; index < itemCount; index++) {
            attributes.add(read());
        }

        RespValue next = read();
        List<RespValue> combined = new ArrayList<>(attributes);
        combined.addAll(next.attributes());
        return new RespValue(combined, next.body());
    }

    private String readStreamedString() throws IOException {
        ByteArrayOutputStream data = new ByteArrayOutputStream();
        while (true) {
            int type = readRequiredByte();
            if (type != TYPE_CHUNK) {
                throw protocolError("expected streamed string chunk");
            }
            long length = parseLength(readTextLine().getBytes(StandardCharsets.ISO_8859_1));
            if (length == 0) {
                return data.toString(StandardCharsets.ISO_8859_1);
            }
            if (length > Integer.MAX_VALUE) {
                throw protocolError("string length is too large");
            }
            data.writeBytes(readBytes((int) length));
            String terminator = readTextLine();
            if (!terminator.isEmpty()) {
                throw protocolError("invalid string terminator");
            }
        }
    }

    private Length readLength(boolean allowNull, boolean allowStreamed) throws IOException {
        String line = readTextLine();
        if (allowNull && line.equals("-1")) {
            return new Length(0, true, false);
        }
        if (allowStreamed && line.equals("?")) {
            return new Length(0, false, true);
        }
        return new Length(parseLength(line.getBytes(StandardCharsets.ISO_8859_1)), false, false);
    }

    private String readString(long length) throws IOException {
        if (length > Integer.MAX_VALUE) {
            throw protocolError("string length is too large");
        }
        String data = new String(readBytes((int) length), StandardCharsets.ISO_8859_1);
        if (!readTextLine().isEmpty()) {
            throw protocolError("invalid string terminator");
        }
        return data;
    }

    private byte[] readBytes(int length) throws IOException {
        byte[] data = input.readNBytes(length);
        if (data.length != length) {
            throw new EOFException("unexpected end of RESP string");
        }
        return data;
    }

    private String readTextLine() throws IOException {
        return new String(readLine(-1), StandardCharsets.ISO_8859_1);
    }

    private byte[] readLine(int first) throws IOException {
        ByteArrayOutputStream line = new ByteArrayOutputStream();
        if (first >= 0) {
            line.write(first);
        }
        while (true) {
            int next = input.read();
            if (next == -1) {
                throw new EOFException("unexpected end of RESP line");
            }
            if (next == '\n') {
                byte[] data = line.toByteArray();
                if (data.length == 0 || data[data.length - 1] != '\r') {
                    throw protocolError("invalid line terminator");
                }
                return java.util.Arrays.copyOf(data, data.length - 1);
            }
            line.write(next);
            if (line.size() > MAX_LINE_BYTES) {
                throw protocolError("line is too long");
            }
        }
    }

    private int readRequiredByte() throws IOException {
        int value = input.read();
        if (value == -1) {
            throw new EndOfStreamException();
        }
        return value;
    }

    private static byte[] encodeValue(RespValue value) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        if (!value.attributes().isEmpty()) {
            output.writeBytes(encodeMap(TYPE_ATTRIBUTE, value.attributes(), false));
        }
        output.writeBytes(encodeCore(value.body()));
        return output.toByteArray();
    }

    private static byte[] encodeCore(RespValue.Body body) throws IOException {
        return switch (body) {
            case RespValue.Simple simple -> marshalLine(TYPE_STRING, simple.text());
            case RespValue.Error error -> marshalLine(TYPE_ERROR, error.text());
            case RespValue.IntegerValue integer -> ascii(":" + integer.value() + "\r\n");
            case RespValue.Bulk bulk ->
                    marshalString(TYPE_BULK, bulk.data(), bulk.streamed());
            case RespValue.Aggregate aggregate -> {
                int type = switch (aggregate.kind()) {
                    case ARRAY -> TYPE_ARRAY;
                    case MAP -> TYPE_MAP;
                    case SET -> TYPE_SET;
                    case PUSH -> TYPE_PUSH;
                };
                yield aggregate.kind() == MAP
                        ? encodeMap(type, aggregate.items(), aggregate.streamed())
                        : encodeAggregate(type, aggregate.items(), aggregate.streamed());
            }
            case RespValue.NullValue nullValue -> marshalNull(nullValue.kind());
            case RespValue.BooleanValue bool -> ascii(bool.value() ? "#t\r\n" : "#f\r\n");
            case RespValue.DoubleValue number ->
                    ascii("," + appendDouble(number.value()) + "\r\n");
            case RespValue.BigNumber bigNumber -> {
                if (!validSignedDigits(bigNumber.digits())) {
                    throw new IOException("invalid big number " + quote(bigNumber.digits()));
                }
                yield marshalLine(TYPE_BIG_NUMBER, bigNumber.digits());
            }
            case RespValue.BulkError error ->
                    marshalString(TYPE_BULK_ERROR, error.data(), false);
            case RespValue.Verbatim verbatim -> {
                if (verbatim.encoding().length() != 3) {
                    throw new IOException("verbatim encoding must be exactly three bytes");
                }
                yield marshalString(
                        TYPE_VERBATIM,
                        verbatim.encoding() + ":" + verbatim.data(),
                        false);
            }
        };
    }

    private static byte[] marshalString(int type, String data, boolean streamed) {
        byte[] bytes = data.getBytes(StandardCharsets.ISO_8859_1);
        if (!streamed) {
            ByteArrayOutputStream output = new ByteArrayOutputStream(bytes.length + 16);
            output.write(type);
            output.writeBytes(ascii(Long.toString(bytes.length)));
            output.writeBytes(ascii("\r\n"));
            output.writeBytes(bytes);
            output.writeBytes(ascii("\r\n"));
            return output.toByteArray();
        }

        ByteArrayOutputStream output = new ByteArrayOutputStream();
        output.write(type);
        output.writeBytes(ascii("?\r\n"));
        for (int offset = 0; offset < bytes.length; offset += 7) {
            int length = Math.min(7, bytes.length - offset);
            output.write(TYPE_CHUNK);
            output.writeBytes(ascii(Integer.toString(length) + "\r\n"));
            output.write(bytes, offset, length);
            output.writeBytes(ascii("\r\n"));
        }
        output.writeBytes(ascii(";0\r\n"));
        return output.toByteArray();
    }

    private static byte[] encodeAggregate(int type, List<RespValue> items, boolean streamed)
            throws IOException {
        if (type == TYPE_PUSH && streamed) {
            throw new IOException("streamed pushes are not supported");
        }
        if (type == TYPE_PUSH && (items.isEmpty() || !isStringValue(items.get(0)))) {
            throw new IOException("push must contain a type element");
        }
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        output.write(type);
        output.writeBytes(ascii(streamed ? "?\r\n" : Integer.toString(items.size()) + "\r\n"));
        for (RespValue item : items) {
            output.writeBytes(encodeValue(item));
        }
        if (streamed) {
            output.writeBytes(ascii(".\r\n"));
        }
        return output.toByteArray();
    }

    private static byte[] encodeMap(int type, List<RespValue> items, boolean streamed)
            throws IOException {
        if (items.size() % 2 != 0) {
            throw new IOException("map has an odd number of elements");
        }
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        output.write(type);
        output.writeBytes(ascii(streamed ? "?\r\n" : Integer.toString(items.size() / 2) + "\r\n"));
        for (RespValue item : items) {
            output.writeBytes(encodeValue(item));
        }
        if (streamed) {
            output.writeBytes(ascii(".\r\n"));
        }
        return output.toByteArray();
    }

    private static byte[] marshalLine(int type, String data) throws IOException {
        if (data.indexOf('\r') >= 0 || data.indexOf('\n') >= 0) {
            throw new IOException("simple RESP values cannot contain CR or LF");
        }
        ByteArrayOutputStream output = new ByteArrayOutputStream(data.length() + 3);
        output.write(type);
        output.writeBytes(ascii(data));
        output.writeBytes(ascii("\r\n"));
        return output.toByteArray();
    }

    private static byte[] marshalNull(RespValue.NullKind kind) {
        return ascii(switch (kind) {
            case BULK -> "$-1\r\n";
            case ARRAY -> "*-1\r\n";
            case RESP3 -> "_\r\n";
        });
    }

    private static byte[] ascii(String value) {
        return value.getBytes(StandardCharsets.ISO_8859_1);
    }

    private static boolean isStringValue(RespValue value) {
        return value.body() instanceof RespValue.Simple
                || value.body() instanceof RespValue.Bulk
                || value.body() instanceof RespValue.Verbatim;
    }

    private static long pairItemCount(long pairs) throws IOException {
        if (pairs > Long.MAX_VALUE / 2) {
            throw protocolError("aggregate length is too large");
        }
        return pairs * 2;
    }

    private static long parseLength(byte[] data) throws IOException {
        if (data.length == 0) {
            throw protocolError("empty length");
        }
        for (byte value : data) {
            if (value < '0' || value > '9') {
                throw protocolError("invalid length " + quote(
                        new String(data, StandardCharsets.ISO_8859_1)));
            }
        }
        try {
            long parsed = Long.parseUnsignedLong(new String(data, StandardCharsets.ISO_8859_1));
            if (parsed < 0) {
                throw protocolError("length is too large");
            }
            return parsed;
        } catch (NumberFormatException error) {
            throw protocolError("invalid length " + quote(
                    new String(data, StandardCharsets.ISO_8859_1)));
        }
    }

    static double parseDouble(String data) {
        String lower = data.toLowerCase(Locale.ROOT);
        switch (lower) {
            case "inf", "+inf" -> {
                return Double.POSITIVE_INFINITY;
            }
            case "-inf" -> {
                return Double.NEGATIVE_INFINITY;
            }
            case "nan", "+nan", "-nan" -> {
                return Double.NaN;
            }
            default -> {
            }
        }
        if ((lower.startsWith("nan(") || lower.startsWith("-nan(")) && lower.endsWith(")")) {
            return Double.NaN;
        }
        if (!validDoubleSyntax(data)) {
            throw new IllegalArgumentException("invalid double");
        }
        double parsed = Double.parseDouble(data);
        if (Double.isInfinite(parsed)
                || (parsed == 0 && containsNonZeroDigit(data))) {
            throw new IllegalArgumentException("double is out of range");
        }
        return parsed;
    }

    private static boolean validDoubleSyntax(String data) {
        if (data.isEmpty()) {
            return false;
        }
        int index = 0;
        if (data.charAt(index) == '+' || data.charAt(index) == '-') {
            index++;
            if (index == data.length()) {
                return false;
            }
        }

        int digits = 0;
        while (index < data.length() && Character.isDigit(data.charAt(index))
                && data.charAt(index) < 128) {
            digits++;
            index++;
        }
        if (digits == 0) {
            return false;
        }

        if (index < data.length() && data.charAt(index) == '.') {
            index++;
            digits = 0;
            while (index < data.length() && Character.isDigit(data.charAt(index))
                    && data.charAt(index) < 128) {
                digits++;
                index++;
            }
            if (digits == 0) {
                return false;
            }
        }

        if (index < data.length() && (data.charAt(index) == 'e' || data.charAt(index) == 'E')) {
            index++;
            if (index < data.length() && (data.charAt(index) == '+' || data.charAt(index) == '-')) {
                index++;
            }
            digits = 0;
            while (index < data.length() && Character.isDigit(data.charAt(index))
                    && data.charAt(index) < 128) {
                digits++;
                index++;
            }
            if (digits == 0) {
                return false;
            }
        }
        return index == data.length();
    }

    static boolean validSignedDigits(String data) {
        if (data.isEmpty()) {
            return false;
        }
        int index = 0;
        if (data.charAt(0) == '+' || data.charAt(0) == '-') {
            index++;
        }
        if (index == data.length()) {
            return false;
        }
        for (; index < data.length(); index++) {
            char ch = data.charAt(index);
            if (ch < '0' || ch > '9') {
                return false;
            }
        }
        return true;
    }

    private static String appendDouble(double number) {
        if (Double.isInfinite(number)) {
            return number > 0 ? "inf" : "-inf";
        }
        if (Double.isNaN(number)) {
            return "nan";
        }
        return Double.toString(number);
    }

    private static boolean containsNonZeroDigit(String data) {
        for (int index = 0; index < data.length(); index++) {
            char ch = data.charAt(index);
            if (ch >= '1' && ch <= '9') {
                return true;
            }
        }
        return false;
    }

    private static String printable(int value) {
        if (value >= 32 && value <= 126) {
            return quote(Character.toString((char) value));
        }
        return Integer.toString(value);
    }

    private static String quote(String value) {
        return "\"" + value + "\"";
    }

    private static IOException protocolError(String message) {
        return new IOException("protocol error: " + message);
    }

    private record Length(long value, boolean nullValue, boolean streamed) {
    }

    private record Escape(int value, int lastIndex) {
    }
}

