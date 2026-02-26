package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jupiter-trading/jupiter/services/position/internal/domain"
	"github.com/shopspring/decimal"
)

// positionColumns are the columns for the positions table in query order.
const positionColumns = `position_id, book_id, instrument_id, net_quantity, avg_entry_price, realized_pnl, updated_at`

// PositionRepository handles persistence of position records.
type PositionRepository struct {
	pool *pgxpool.Pool
}

// NewPositionRepository creates a new PositionRepository.
func NewPositionRepository(pool *pgxpool.Pool) *PositionRepository {
	return &PositionRepository{pool: pool}
}

// scanPosition scans a row into a Position domain object.
func scanPosition(row pgx.Row) (*domain.Position, error) {
	var p domain.Position
	var netQuantity, avgEntryPrice, realizedPnl string

	err := row.Scan(
		&p.PositionID,
		&p.BookID,
		&p.InstrumentID,
		&netQuantity,
		&avgEntryPrice,
		&realizedPnl,
		&p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	p.NetQuantity, _ = decimal.NewFromString(netQuantity)
	p.AvgEntryPrice, _ = decimal.NewFromString(avgEntryPrice)
	p.RealizedPnl, _ = decimal.NewFromString(realizedPnl)

	return &p, nil
}

// scanPositions scans multiple rows into a slice of Position domain objects.
func scanPositions(rows pgx.Rows) ([]domain.Position, error) {
	var positions []domain.Position
	for rows.Next() {
		var p domain.Position
		var netQuantity, avgEntryPrice, realizedPnl string

		err := rows.Scan(
			&p.PositionID,
			&p.BookID,
			&p.InstrumentID,
			&netQuantity,
			&avgEntryPrice,
			&realizedPnl,
			&p.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan position row: %w", err)
		}

		p.NetQuantity, _ = decimal.NewFromString(netQuantity)
		p.AvgEntryPrice, _ = decimal.NewFromString(avgEntryPrice)
		p.RealizedPnl, _ = decimal.NewFromString(realizedPnl)

		positions = append(positions, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate position rows: %w", err)
	}

	return positions, nil
}

// GetByBookAndInstrument retrieves a position for a specific book and instrument.
// Returns nil, nil if no position exists.
func (r *PositionRepository) GetByBookAndInstrument(ctx context.Context, bookID, instrumentID uuid.UUID) (*domain.Position, error) {
	query := fmt.Sprintf(
		`SELECT %s FROM positions WHERE book_id = $1 AND instrument_id = $2`,
		positionColumns,
	)
	row := r.pool.QueryRow(ctx, query, bookID, instrumentID)

	pos, err := scanPosition(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("get position by book and instrument: %w", err)
	}

	return pos, nil
}

// ListByBook retrieves all positions for a given book.
func (r *PositionRepository) ListByBook(ctx context.Context, bookID uuid.UUID) ([]domain.Position, error) {
	query := fmt.Sprintf(
		`SELECT %s FROM positions WHERE book_id = $1 ORDER BY updated_at DESC`,
		positionColumns,
	)
	rows, err := r.pool.Query(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("list positions by book: %w", err)
	}
	defer rows.Close()

	positions, err := scanPositions(rows)
	if err != nil {
		return nil, err
	}

	return positions, nil
}

// ListAll retrieves all positions across all books.
func (r *PositionRepository) ListAll(ctx context.Context) ([]domain.Position, error) {
	query := fmt.Sprintf(
		`SELECT %s FROM positions ORDER BY updated_at DESC`,
		positionColumns,
	)
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list all positions: %w", err)
	}
	defer rows.Close()

	positions, err := scanPositions(rows)
	if err != nil {
		return nil, err
	}

	return positions, nil
}

// Upsert inserts a new position or updates an existing one atomically.
// The conflict resolution uses the (book_id, instrument_id) unique constraint.
func (r *PositionRepository) Upsert(ctx context.Context, pos *domain.Position) error {
	if pos.PositionID == uuid.Nil {
		pos.PositionID = uuid.New()
	}
	pos.UpdatedAt = time.Now().UTC()

	query := `INSERT INTO positions (
		position_id, book_id, instrument_id, net_quantity, avg_entry_price, realized_pnl, updated_at
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7
	)
	ON CONFLICT (book_id, instrument_id) DO UPDATE SET
		net_quantity   = EXCLUDED.net_quantity,
		avg_entry_price = EXCLUDED.avg_entry_price,
		realized_pnl   = EXCLUDED.realized_pnl,
		updated_at     = EXCLUDED.updated_at`

	_, err := r.pool.Exec(ctx, query,
		pos.PositionID,
		pos.BookID,
		pos.InstrumentID,
		pos.NetQuantity.String(),
		pos.AvgEntryPrice.String(),
		pos.RealizedPnl.String(),
		pos.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert position: %w", err)
	}

	return nil
}
