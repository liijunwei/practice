package dev.example.redis;

import java.io.IOException;

final class EndOfStreamException extends IOException {
    EndOfStreamException() {
        super("end of stream");
    }
}

