CREATE TABLE instruments (
    instrument_id   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    symbol          TEXT NOT NULL UNIQUE,
    underlying      TEXT NOT NULL,
    asset_class     TEXT NOT NULL CHECK (asset_class IN ('crypto', 'equity', 'fx', 'rates', 'commodity')),
    instrument_type TEXT NOT NULL CHECK (instrument_type IN ('spot', 'future', 'perpetual', 'option', 'swap', 'forward')),

    -- option-specific
    option_type     TEXT CHECK (option_type IN ('call', 'put')),
    strike          NUMERIC,
    expiry          TIMESTAMPTZ,
    exercise_style  TEXT CHECK (exercise_style IN ('european', 'american')),

    -- future/forward-specific
    delivery_date   TIMESTAMPTZ,
    contract_size   NUMERIC NOT NULL DEFAULT 1,

    -- settlement
    settlement_ccy  TEXT NOT NULL,
    quote_ccy       TEXT NOT NULL,
    base_ccy        TEXT NOT NULL,

    -- venue info
    exchange        TEXT,
    exchange_symbol TEXT,

    tick_size       NUMERIC,
    lot_size        NUMERIC,
    min_order_size  NUMERIC,

    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_instruments_underlying ON instruments(underlying);
CREATE INDEX idx_instruments_asset_class ON instruments(asset_class);
CREATE INDEX idx_instruments_type ON instruments(instrument_type);
CREATE INDEX idx_instruments_exchange ON instruments(exchange);
CREATE INDEX idx_instruments_expiry ON instruments(expiry);
