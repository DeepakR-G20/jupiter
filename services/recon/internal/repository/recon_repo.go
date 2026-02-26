package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/jupiter-trading/jupiter/services/recon/internal/domain"
)

// Column lists for query construction.
const runColumns = `run_id, exchange, breaks_found, positions_matched, status, started_at, completed_at`
const breakColumns = `break_id, run_id, exchange, instrument_symbol, break_type, internal_quantity, external_quantity, quantity_diff, internal_price, external_price, status, resolution, resolved_by, detected_at, resolved_at`

// ReconRepository handles persistence of reconciliation runs and breaks.
type ReconRepository struct {
	pool *pgxpool.Pool
}

// NewReconRepository creates a new ReconRepository.
func NewReconRepository(pool *pgxpool.Pool) *ReconRepository {
	return &ReconRepository{pool: pool}
}

// ---------------------------------------------------------------------------
// Recon Runs
// ---------------------------------------------------------------------------

// CreateRun inserts a new reconciliation run record.
func (r *ReconRepository) CreateRun(ctx context.Context, run *domain.ReconRun) error {
	query := `INSERT INTO recon_runs (run_id, exchange, breaks_found, positions_matched, status, started_at, completed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`

	_, err := r.pool.Exec(ctx, query,
		run.RunID,
		run.Exchange,
		run.BreaksFound,
		run.PositionsMatched,
		run.Status,
		run.StartedAt,
		run.CompletedAt,
	)
	if err != nil {
		return fmt.Errorf("create recon run: %w", err)
	}
	return nil
}

// UpdateRun updates an existing reconciliation run record.
func (r *ReconRepository) UpdateRun(ctx context.Context, run *domain.ReconRun) error {
	query := `UPDATE recon_runs
		SET breaks_found = $2, positions_matched = $3, status = $4, completed_at = $5
		WHERE run_id = $1`

	tag, err := r.pool.Exec(ctx, query,
		run.RunID,
		run.BreaksFound,
		run.PositionsMatched,
		run.Status,
		run.CompletedAt,
	)
	if err != nil {
		return fmt.Errorf("update recon run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("recon run %s not found", run.RunID)
	}
	return nil
}

// GetRun retrieves a single reconciliation run by ID.
func (r *ReconRepository) GetRun(ctx context.Context, runID uuid.UUID) (*domain.ReconRun, error) {
	query := fmt.Sprintf(`SELECT %s FROM recon_runs WHERE run_id = $1`, runColumns)
	row := r.pool.QueryRow(ctx, query, runID)

	run, err := scanRun(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("get recon run: %w", err)
	}
	return run, nil
}

// scanRun scans a single row into a ReconRun domain object.
func scanRun(row pgx.Row) (*domain.ReconRun, error) {
	var run domain.ReconRun
	err := row.Scan(
		&run.RunID,
		&run.Exchange,
		&run.BreaksFound,
		&run.PositionsMatched,
		&run.Status,
		&run.StartedAt,
		&run.CompletedAt,
	)
	if err != nil {
		return nil, err
	}
	return &run, nil
}

// ---------------------------------------------------------------------------
// Breaks
// ---------------------------------------------------------------------------

// CreateBreak inserts a new break record.
func (r *ReconRepository) CreateBreak(ctx context.Context, brk *domain.Break) error {
	query := `INSERT INTO recon_breaks (
		break_id, run_id, exchange, instrument_symbol, break_type,
		internal_quantity, external_quantity, quantity_diff,
		internal_price, external_price,
		status, resolution, resolved_by, detected_at, resolved_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`

	_, err := r.pool.Exec(ctx, query,
		brk.BreakID,
		brk.RunID,
		brk.Exchange,
		brk.InstrumentSymbol,
		brk.BreakType,
		brk.InternalQuantity.String(),
		brk.ExternalQuantity.String(),
		brk.QuantityDiff.String(),
		brk.InternalPrice.String(),
		brk.ExternalPrice.String(),
		brk.Status,
		brk.Resolution,
		brk.ResolvedBy,
		brk.DetectedAt,
		brk.ResolvedAt,
	)
	if err != nil {
		return fmt.Errorf("create recon break: %w", err)
	}
	return nil
}

// GetBreak retrieves a single break by ID.
func (r *ReconRepository) GetBreak(ctx context.Context, breakID uuid.UUID) (*domain.Break, error) {
	query := fmt.Sprintf(`SELECT %s FROM recon_breaks WHERE break_id = $1`, breakColumns)
	row := r.pool.QueryRow(ctx, query, breakID)

	brk, err := scanBreak(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("get recon break: %w", err)
	}
	return brk, nil
}

// GetBreaks retrieves breaks with optional filtering by status and exchange.
// Pass empty strings to skip filtering on that field.
func (r *ReconRepository) GetBreaks(ctx context.Context, status, exchange string) ([]domain.Break, error) {
	query := fmt.Sprintf(`SELECT %s FROM recon_breaks WHERE 1=1`, breakColumns)
	args := make([]any, 0)
	argIdx := 1

	if status != "" {
		query += fmt.Sprintf(` AND status = $%d`, argIdx)
		args = append(args, status)
		argIdx++
	}
	if exchange != "" {
		query += fmt.Sprintf(` AND exchange = $%d`, argIdx)
		args = append(args, exchange)
		argIdx++
	}

	query += ` ORDER BY detected_at DESC`

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get recon breaks: %w", err)
	}
	defer rows.Close()

	return scanBreaks(rows)
}

// UpdateBreak updates an existing break record.
func (r *ReconRepository) UpdateBreak(ctx context.Context, brk *domain.Break) error {
	query := `UPDATE recon_breaks
		SET status = $2, resolution = $3, resolved_by = $4, resolved_at = $5
		WHERE break_id = $1`

	tag, err := r.pool.Exec(ctx, query,
		brk.BreakID,
		brk.Status,
		brk.Resolution,
		brk.ResolvedBy,
		brk.ResolvedAt,
	)
	if err != nil {
		return fmt.Errorf("update recon break: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("recon break %s not found", brk.BreakID)
	}
	return nil
}

// scanBreak scans a single row into a Break domain object.
func scanBreak(row pgx.Row) (*domain.Break, error) {
	var brk domain.Break
	var intQty, extQty, qtyDiff, intPrice, extPrice string

	err := row.Scan(
		&brk.BreakID,
		&brk.RunID,
		&brk.Exchange,
		&brk.InstrumentSymbol,
		&brk.BreakType,
		&intQty,
		&extQty,
		&qtyDiff,
		&intPrice,
		&extPrice,
		&brk.Status,
		&brk.Resolution,
		&brk.ResolvedBy,
		&brk.DetectedAt,
		&brk.ResolvedAt,
	)
	if err != nil {
		return nil, err
	}

	brk.InternalQuantity, _ = decimal.NewFromString(intQty)
	brk.ExternalQuantity, _ = decimal.NewFromString(extQty)
	brk.QuantityDiff, _ = decimal.NewFromString(qtyDiff)
	brk.InternalPrice, _ = decimal.NewFromString(intPrice)
	brk.ExternalPrice, _ = decimal.NewFromString(extPrice)

	return &brk, nil
}

// scanBreaks scans multiple rows into a slice of Break domain objects.
func scanBreaks(rows pgx.Rows) ([]domain.Break, error) {
	breaks := make([]domain.Break, 0)
	for rows.Next() {
		var brk domain.Break
		var intQty, extQty, qtyDiff, intPrice, extPrice string

		err := rows.Scan(
			&brk.BreakID,
			&brk.RunID,
			&brk.Exchange,
			&brk.InstrumentSymbol,
			&brk.BreakType,
			&intQty,
			&extQty,
			&qtyDiff,
			&intPrice,
			&extPrice,
			&brk.Status,
			&brk.Resolution,
			&brk.ResolvedBy,
			&brk.DetectedAt,
			&brk.ResolvedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan break row: %w", err)
		}

		brk.InternalQuantity, _ = decimal.NewFromString(intQty)
		brk.ExternalQuantity, _ = decimal.NewFromString(extQty)
		brk.QuantityDiff, _ = decimal.NewFromString(qtyDiff)
		brk.InternalPrice, _ = decimal.NewFromString(intPrice)
		brk.ExternalPrice, _ = decimal.NewFromString(extPrice)

		breaks = append(breaks, brk)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate break rows: %w", err)
	}
	return breaks, nil
}

// ---------------------------------------------------------------------------
// Recon Status (aggregated)
// ---------------------------------------------------------------------------

// GetReconStatus returns aggregated reconciliation status across all exchanges.
func (r *ReconRepository) GetReconStatus(ctx context.Context) (lastRun *time.Time, openBreaks int, resolvedToday int, exchangeStatuses []domain.ExchangeReconStatus, err error) {
	// Get the last run time across all exchanges.
	err = r.pool.QueryRow(ctx,
		`SELECT MAX(started_at) FROM recon_runs`,
	).Scan(&lastRun)
	if err != nil {
		err = fmt.Errorf("get last run time: %w", err)
		return
	}

	// Count open breaks.
	err = r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM recon_breaks WHERE status = 'open'`,
	).Scan(&openBreaks)
	if err != nil {
		err = fmt.Errorf("count open breaks: %w", err)
		return
	}

	// Count breaks resolved today.
	todayStart := time.Now().UTC().Truncate(24 * time.Hour)
	err = r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM recon_breaks WHERE status = 'resolved' AND resolved_at >= $1`,
		todayStart,
	).Scan(&resolvedToday)
	if err != nil {
		err = fmt.Errorf("count resolved today: %w", err)
		return
	}

	// Per-exchange status. For each exchange, get the latest run and open break count.
	rows, queryErr := r.pool.Query(ctx, `
		SELECT
			r.exchange,
			MAX(r.started_at) AS last_recon,
			COALESCE(SUM(CASE WHEN r.run_id = latest.run_id THEN r.positions_matched ELSE 0 END), 0) AS positions_matched,
			COUNT(b.break_id) FILTER (WHERE b.status = 'open') AS open_breaks,
			CASE
				WHEN COUNT(b.break_id) FILTER (WHERE b.status = 'open') = 0 THEN 'clean'
				ELSE 'breaks_detected'
			END AS status
		FROM recon_runs r
		LEFT JOIN LATERAL (
			SELECT run_id FROM recon_runs r2
			WHERE r2.exchange = r.exchange
			ORDER BY r2.started_at DESC LIMIT 1
		) latest ON TRUE
		LEFT JOIN recon_breaks b ON b.exchange = r.exchange
		GROUP BY r.exchange
		ORDER BY r.exchange
	`)
	if queryErr != nil {
		err = fmt.Errorf("get exchange statuses: %w", queryErr)
		return
	}
	defer rows.Close()

	exchangeStatuses = make([]domain.ExchangeReconStatus, 0)
	for rows.Next() {
		var es domain.ExchangeReconStatus
		if scanErr := rows.Scan(
			&es.Exchange,
			&es.LastRecon,
			&es.PositionsMatched,
			&es.OpenBreaks,
			&es.Status,
		); scanErr != nil {
			err = fmt.Errorf("scan exchange status: %w", scanErr)
			return
		}
		exchangeStatuses = append(exchangeStatuses, es)
	}
	if rows.Err() != nil {
		err = fmt.Errorf("iterate exchange statuses: %w", rows.Err())
		return
	}

	return
}

// GetInternalPositions retrieves internal positions joined with instrument data,
// filtered by exchange. This is used during reconciliation to compare with
// external exchange data.
func (r *ReconRepository) GetInternalPositions(ctx context.Context, exchange string) ([]domain.InternalPosition, error) {
	query := `
		SELECT i.symbol, i.exchange, p.net_quantity, p.avg_entry_price
		FROM positions p
		JOIN instruments i ON i.instrument_id = p.instrument_id
		WHERE i.exchange = $1 AND i.is_active = TRUE
		ORDER BY i.symbol
	`

	rows, err := r.pool.Query(ctx, query, exchange)
	if err != nil {
		return nil, fmt.Errorf("get internal positions for exchange %s: %w", exchange, err)
	}
	defer rows.Close()

	positions := make([]domain.InternalPosition, 0)
	for rows.Next() {
		var ip domain.InternalPosition
		var netQty, avgPrice string

		if err := rows.Scan(&ip.InstrumentSymbol, &ip.Exchange, &netQty, &avgPrice); err != nil {
			return nil, fmt.Errorf("scan internal position: %w", err)
		}

		ip.NetQuantity, _ = decimal.NewFromString(netQty)
		ip.AvgEntryPrice, _ = decimal.NewFromString(avgPrice)
		positions = append(positions, ip)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate internal positions: %w", err)
	}

	return positions, nil
}
