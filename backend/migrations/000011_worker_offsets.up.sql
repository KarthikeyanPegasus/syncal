-- Durable committed-offset store for partition-based Kafka consumers.
-- The outbound worker uses explicit partition assignment (not consumer groups)
-- and writes its committed offset here so it survives Redis restarts.
CREATE TABLE IF NOT EXISTS worker_offsets (
    worker_id   TEXT        NOT NULL,
    partition   INT         NOT NULL,
    "offset"    BIGINT      NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (worker_id, partition)
);
