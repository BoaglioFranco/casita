ALTER TABLE calendar_events
ADD version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0);

CREATE TABLE outbox (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    aggregate_type TEXT NOT NULL,
    aggregate_id UUID NOT NULL,
    event_type TEXT NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT current_timestamp
);
