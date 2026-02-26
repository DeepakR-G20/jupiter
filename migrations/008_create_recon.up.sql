CREATE TABLE IF NOT EXISTS recon_runs (
    run_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    exchange TEXT NOT NULL,
    breaks_found INT NOT NULL DEFAULT 0,
    positions_matched INT NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'running',
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX idx_recon_runs_exchange ON recon_runs(exchange);
CREATE INDEX idx_recon_runs_started_at ON recon_runs(started_at DESC);

CREATE TABLE IF NOT EXISTS recon_breaks (
    break_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id UUID NOT NULL REFERENCES recon_runs(run_id),
    exchange TEXT NOT NULL,
    instrument_symbol TEXT NOT NULL,
    break_type TEXT NOT NULL,
    internal_quantity NUMERIC(28,12) NOT NULL DEFAULT 0,
    external_quantity NUMERIC(28,12) NOT NULL DEFAULT 0,
    quantity_diff NUMERIC(28,12) NOT NULL DEFAULT 0,
    internal_price NUMERIC(28,12) NOT NULL DEFAULT 0,
    external_price NUMERIC(28,12) NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'open',
    resolution TEXT NOT NULL DEFAULT '',
    resolved_by TEXT NOT NULL DEFAULT '',
    detected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ
);

CREATE INDEX idx_recon_breaks_run_id ON recon_breaks(run_id);
CREATE INDEX idx_recon_breaks_status ON recon_breaks(status);
CREATE INDEX idx_recon_breaks_exchange ON recon_breaks(exchange);
