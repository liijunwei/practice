package dev.example.redis;

import java.io.IOException;
import java.util.List;

interface Persistence {
    void write(List<RespValue> command) throws IOException;

    void rewrite(List<RespValue> commands) throws IOException;
}

