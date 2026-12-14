CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE movies (
    id         BIGSERIAL    PRIMARY KEY,
    title      TEXT         NOT NULL,
    year       INTEGER      NOT NULL,
    runtime    INTEGER      NOT NULL,
    genres     TEXT[]       NOT NULL,
    version    INTEGER      NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT movies_runtime_check CHECK (runtime > 0),
    CONSTRAINT movies_year_check CHECK (year BETWEEN 1888 AND EXTRACT(YEAR FROM NOW())::INTEGER),
    CONSTRAINT genres_length_check CHECK (CARDINALITY(genres) BETWEEN 1 AND 5)
);

CREATE INDEX movies_title_idx ON movies USING GIN (to_tsvector('english', title));
CREATE INDEX movies_genres_idx ON movies USING GIN (genres);

CREATE TABLE users (
    id            BIGSERIAL    PRIMARY KEY,
    name          TEXT         NOT NULL,
    email         CITEXT       UNIQUE NOT NULL,
    password_hash BYTEA        NOT NULL,
    status        VARCHAR(50)  NOT NULL,
    version       INTEGER      NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE TABLE tokens (
    hash       BYTEA        PRIMARY KEY,
    user_id    BIGINT       NOT NULL REFERENCES users ON DELETE CASCADE,
    scope      TEXT         NOT NULL,
    expire_at  TIMESTAMPTZ  NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE TABLE permissions (
    id         BIGSERIAL    PRIMARY KEY,
    code       TEXT         UNIQUE NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE TABLE user_permissions (
    user_id       BIGINT      NOT NULL REFERENCES users ON DELETE CASCADE,
    permission_id BIGINT      NOT NULL REFERENCES permissions ON DELETE CASCADE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, permission_id)
);

INSERT INTO permissions (code) VALUES
    ('movies:read'),
    ('movies:write');
