package dev.example.redis;

import java.util.List;
import java.util.Objects;

/**
 * A RESP value plus the attribute metadata that applies to it.
 *
 * <p>Body is a sealed sum type so each variant carries only its applicable data.</p>
 */
public record RespValue(List<RespValue> attributes, Body body) {
    public RespValue {
        attributes = List.copyOf(attributes);
        Objects.requireNonNull(body, "body");
    }

    public RespValue(Body body) {
        this(List.of(), body);
    }

    public static RespValue simple(String text) {
        return new RespValue(new Simple(text));
    }

    public static RespValue error(String text) {
        return new RespValue(new Error(text));
    }

    public static RespValue integer(long value) {
        return new RespValue(new IntegerValue(value));
    }

    public static RespValue bulk(String data) {
        return new RespValue(new Bulk(data, false));
    }

    public static RespValue nullValue() {
        return new RespValue(new NullValue(NullKind.BULK));
    }

    public static RespValue array(List<RespValue> items) {
        return new RespValue(new Aggregate(AggregateKind.ARRAY, items, false));
    }

    public static RespValue array(List<RespValue> items, boolean streamed) {
        return new RespValue(new Aggregate(AggregateKind.ARRAY, items, streamed));
    }

    public boolean isBulk() {
        return body instanceof Bulk;
    }

    public String bulkData() {
        return ((Bulk) body).data();
    }

    public boolean isError() {
        return body instanceof Error;
    }

    public String errorText() {
        return ((Error) body).text();
    }

    public boolean isNull() {
        return body instanceof NullValue;
    }

    public RespValue withAttributes(List<RespValue> values) {
        return new RespValue(values, body);
    }

    public sealed interface Body permits
            Simple,
            Error,
            IntegerValue,
            Bulk,
            Aggregate,
            NullValue,
            BooleanValue,
            DoubleValue,
            BigNumber,
            BulkError,
            Verbatim {
    }

    public record Simple(String text) implements Body {
        public Simple {
            Objects.requireNonNull(text, "text");
        }
    }

    public record Error(String text) implements Body {
        public Error {
            Objects.requireNonNull(text, "text");
        }
    }

    public record IntegerValue(long value) implements Body {
    }

    public record Bulk(String data, boolean streamed) implements Body {
        public Bulk {
            Objects.requireNonNull(data, "data");
        }
    }

    public enum AggregateKind {
        ARRAY,
        MAP,
        SET,
        PUSH
    }

    public record Aggregate(
            AggregateKind kind,
            List<RespValue> items,
            boolean streamed
    ) implements Body {
        public Aggregate {
            Objects.requireNonNull(kind, "kind");
            items = List.copyOf(items);
        }
    }

    public enum NullKind {
        BULK,
        ARRAY,
        RESP3
    }

    public record NullValue(NullKind kind) implements Body {
        public NullValue {
            Objects.requireNonNull(kind, "kind");
        }
    }

    public record BooleanValue(boolean value) implements Body {
    }

    public record DoubleValue(double value) implements Body {
    }

    public record BigNumber(String digits) implements Body {
        public BigNumber {
            Objects.requireNonNull(digits, "digits");
        }
    }

    public record BulkError(String data) implements Body {
        public BulkError {
            Objects.requireNonNull(data, "data");
        }
    }

    public record Verbatim(String encoding, String data) implements Body {
        public Verbatim {
            Objects.requireNonNull(encoding, "encoding");
            Objects.requireNonNull(data, "data");
        }
    }
}

