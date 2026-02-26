CREATE TABLE trades (
    trade_id          UUID PRIMARY KEY,
    external_trade_id TEXT,
    book_id           UUID NOT NULL REFERENCES books(book_id),
    instrument_id     UUID NOT NULL REFERENCES instruments(instrument_id),

    trade_status      TEXT NOT NULL CHECK (trade_status IN (
        'live', 'amended', 'cancelled', 'expired', 'matured'
    )),
    direction         TEXT NOT NULL CHECK (direction IN ('buy', 'sell')),
    quantity          NUMERIC NOT NULL,
    price             NUMERIC NOT NULL,
    notional          NUMERIC NOT NULL,

    trade_date        TIMESTAMPTZ NOT NULL,
    settlement_date   TIMESTAMPTZ,

    -- counterparty
    counterparty      TEXT,
    venue             TEXT,

    -- fees
    commission        NUMERIC DEFAULT 0,
    fees              NUMERIC DEFAULT 0,

    -- metadata
    trader_id         UUID NOT NULL REFERENCES users(user_id),
    strategy_tag      TEXT,
    notes             TEXT,

    -- version tracking (links to event store)
    version           INT NOT NULL DEFAULT 1,
    latest_event_id   UUID NOT NULL REFERENCES trade_events(event_id),

    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_trades_book ON trades(book_id);
CREATE INDEX idx_trades_instrument ON trades(instrument_id);
CREATE INDEX idx_trades_status ON trades(trade_status);
CREATE INDEX idx_trades_trade_date ON trades(trade_date);
CREATE INDEX idx_trades_trader ON trades(trader_id);
CREATE INDEX idx_trades_venue ON trades(venue);
CREATE INDEX idx_trades_strategy ON trades(strategy_tag);
