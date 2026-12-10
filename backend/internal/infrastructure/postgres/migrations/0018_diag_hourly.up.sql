CREATE TABLE diag_hourly (
    bucket TIMESTAMPTZ NOT NULL,
    region TEXT NOT NULL,
    proto TEXT NOT NULL,
    mode TEXT NOT NULL,
    result TEXT NOT NULL,
    samples BIGINT NOT NULL CHECK (samples > 0),
    latency_sum BIGINT NOT NULL,
    speed_sum BIGINT NOT NULL,
    PRIMARY KEY (bucket, region, proto, mode, result)
);

-- Restore the legacy structure on rollback, but never restore sensitive data.
TRUNCATE TABLE diag_events;
