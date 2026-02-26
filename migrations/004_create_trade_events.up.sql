CREATE TABLE trade_events (
    event_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    trade_id        UUID NOT NULL,
    event_type      TEXT NOT NULL CHECK (event_type IN (
        'trade.created', 'trade.amended', 'trade.cancelled',
        'trade.expired', 'trade.matured'
    )),
    event_version   INT NOT NULL,

    -- full trade snapshot at this point in time
    payload         JSONB NOT NULL,

    -- what changed (for amendments)
    diff            JSONB,

    -- audit
    actor_id        UUID NOT NULL REFERENCES users(user_id),
    actor_ip        INET,
    reason          TEXT,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE(trade_id, event_version)
);

CREATE INDEX idx_trade_events_trade_id ON trade_events(trade_id);
CREATE INDEX idx_trade_events_type ON trade_events(event_type);
CREATE INDEX idx_trade_events_created ON trade_events(created_at);

-- Enforce append-only: prevent UPDATE and DELETE
CREATE OR REPLACE FUNCTION prevent_event_mutation()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'trade_events table is append-only. UPDATE and DELETE are prohibited.';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER no_update_trade_events
    BEFORE UPDATE OR DELETE ON trade_events
    FOR EACH ROW
    EXECUTE FUNCTION prevent_event_mutation();
