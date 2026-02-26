CREATE TABLE market_data_ticks (
    tick_id         BIGSERIAL PRIMARY KEY,
    instrument_id   UUID NOT NULL REFERENCES instruments(instrument_id),
    timestamp       TIMESTAMPTZ NOT NULL,

    bid_price       NUMERIC,
    ask_price       NUMERIC,
    last_price      NUMERIC,
    mark_price      NUMERIC,
    index_price     NUMERIC,

    bid_size        NUMERIC,
    ask_size        NUMERIC,
    last_size       NUMERIC,
    volume_24h      NUMERIC,
    open_interest   NUMERIC,

    -- options-specific
    implied_vol     NUMERIC,

    source          TEXT NOT NULL,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_md_ticks_instrument_time ON market_data_ticks(instrument_id, timestamp DESC);
CREATE INDEX idx_md_ticks_source ON market_data_ticks(source);
