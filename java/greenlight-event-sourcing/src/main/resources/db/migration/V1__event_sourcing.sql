CREATE TABLE events (
    aggregate_type VARCHAR(100) NOT NULL,
    aggregate_id   UUID         NOT NULL,
    version        INTEGER      NOT NULL,
    parent_id      UUID,
    event_type     VARCHAR(100) NOT NULL,
    payload        JSONB        NOT NULL,
    created_at     TIMESTAMPTZ  NOT NULL,
    PRIMARY KEY (aggregate_id, version)
);

CREATE INDEX events_aggregate_type_idx ON events (aggregate_type);

CREATE TABLE accounts (
    id         UUID           PRIMARY KEY,
    balance    NUMERIC        NOT NULL,
    available  NUMERIC        NOT NULL,
    pending    NUMERIC        NOT NULL,
    created_at TIMESTAMPTZ    NOT NULL,
    updated_at TIMESTAMPTZ    NOT NULL,
    version    INTEGER        NOT NULL
);
