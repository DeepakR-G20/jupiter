CREATE TABLE positions (
    position_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    book_id          UUID NOT NULL REFERENCES books(book_id),
    instrument_id    UUID NOT NULL REFERENCES instruments(instrument_id),

    net_quantity     NUMERIC NOT NULL DEFAULT 0,
    avg_entry_price  NUMERIC NOT NULL DEFAULT 0,
    realized_pnl     NUMERIC NOT NULL DEFAULT 0,

    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE(book_id, instrument_id)
);

CREATE INDEX idx_positions_book ON positions(book_id);
CREATE INDEX idx_positions_instrument ON positions(instrument_id);
