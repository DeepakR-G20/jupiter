package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jupiter-trading/jupiter/services/trade/internal/domain"
	"github.com/shopspring/decimal"
)

// TradeRepository handles persistence of trade records.
type TradeRepository struct {
	pool *pgxpool.Pool
}

// NewTradeRepository creates a new TradeRepository.
func NewTradeRepository(pool *pgxpool.Pool) *TradeRepository {
	return &TradeRepository{pool: pool}
}

// tradeColumns are the columns for the trades table in insertion order.
const tradeColumns = `trade_id, external_trade_id, book_id, instrument_id, trade_status,
	direction, quantity, price, notional, trade_date, settlement_date,
	counterparty, venue, commission, fees, trader_id, strategy_tag, notes,
	version, latest_event_id, created_at, updated_at`

// scanTrade scans a row into a Trade domain object.
func scanTrade(row pgx.Row) (*domain.Trade, error) {
	var t domain.Trade
	var quantity, price, notional, commission, fees string

	err := row.Scan(
		&t.TradeID,
		&t.ExternalTradeID,
		&t.BookID,
		&t.InstrumentID,
		&t.TradeStatus,
		&t.Direction,
		&quantity,
		&price,
		&notional,
		&t.TradeDate,
		&t.SettlementDate,
		&t.Counterparty,
		&t.Venue,
		&commission,
		&fees,
		&t.TraderID,
		&t.StrategyTag,
		&t.Notes,
		&t.Version,
		&t.LatestEventID,
		&t.CreatedAt,
		&t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	t.Quantity, _ = decimal.NewFromString(quantity)
	t.Price, _ = decimal.NewFromString(price)
	t.Notional, _ = decimal.NewFromString(notional)
	t.Commission, _ = decimal.NewFromString(commission)
	t.Fees, _ = decimal.NewFromString(fees)

	return &t, nil
}

// scanTrades scans multiple rows into a slice of Trade domain objects.
func scanTrades(rows pgx.Rows) ([]domain.Trade, error) {
	var trades []domain.Trade
	for rows.Next() {
		var t domain.Trade
		var quantity, price, notional, commission, fees string

		err := rows.Scan(
			&t.TradeID,
			&t.ExternalTradeID,
			&t.BookID,
			&t.InstrumentID,
			&t.TradeStatus,
			&t.Direction,
			&quantity,
			&price,
			&notional,
			&t.TradeDate,
			&t.SettlementDate,
			&t.Counterparty,
			&t.Venue,
			&commission,
			&fees,
			&t.TraderID,
			&t.StrategyTag,
			&t.Notes,
			&t.Version,
			&t.LatestEventID,
			&t.CreatedAt,
			&t.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan trade row: %w", err)
		}

		t.Quantity, _ = decimal.NewFromString(quantity)
		t.Price, _ = decimal.NewFromString(price)
		t.Notional, _ = decimal.NewFromString(notional)
		t.Commission, _ = decimal.NewFromString(commission)
		t.Fees, _ = decimal.NewFromString(fees)

		trades = append(trades, t)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate trade rows: %w", err)
	}

	return trades, nil
}

// CreateTrade inserts a new trade record within the given transaction.
func (r *TradeRepository) CreateTrade(ctx context.Context, tx pgx.Tx, trade *domain.Trade) error {
	query := fmt.Sprintf(`INSERT INTO trades (%s) VALUES (
		$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
		$11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22
	)`, tradeColumns)

	_, err := tx.Exec(ctx, query,
		trade.TradeID,
		trade.ExternalTradeID,
		trade.BookID,
		trade.InstrumentID,
		trade.TradeStatus,
		trade.Direction,
		trade.Quantity.String(),
		trade.Price.String(),
		trade.Notional.String(),
		trade.TradeDate,
		trade.SettlementDate,
		trade.Counterparty,
		trade.Venue,
		trade.Commission.String(),
		trade.Fees.String(),
		trade.TraderID,
		trade.StrategyTag,
		trade.Notes,
		trade.Version,
		trade.LatestEventID,
		trade.CreatedAt,
		trade.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert trade: %w", err)
	}

	return nil
}

// GetByID retrieves a trade by its unique identifier.
func (r *TradeRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Trade, error) {
	query := fmt.Sprintf(`SELECT %s FROM trades WHERE trade_id = $1`, tradeColumns)
	row := r.pool.QueryRow(ctx, query, id)

	trade, err := scanTrade(row)
	if err != nil {
		return nil, fmt.Errorf("get trade by id: %w", err)
	}

	return trade, nil
}

// ListTrades retrieves trades matching the given filters, returning results and total count.
func (r *TradeRepository) ListTrades(ctx context.Context, filters domain.TradeFilter) ([]domain.Trade, int, error) {
	var conditions []string
	var args []interface{}
	argIdx := 1

	addCondition := func(clause string, val interface{}) {
		conditions = append(conditions, fmt.Sprintf(clause, argIdx))
		args = append(args, val)
		argIdx++
	}

	if filters.BookID != nil {
		addCondition("book_id = $%d", *filters.BookID)
	}
	if filters.InstrumentID != nil {
		addCondition("instrument_id = $%d", *filters.InstrumentID)
	}
	if filters.TradeStatus != nil {
		addCondition("trade_status = $%d", string(*filters.TradeStatus))
	}
	if filters.Direction != nil {
		addCondition("direction = $%d", string(*filters.Direction))
	}
	if filters.TraderID != nil {
		addCondition("trader_id = $%d", *filters.TraderID)
	}
	if filters.Counterparty != nil {
		addCondition("counterparty = $%d", *filters.Counterparty)
	}
	if filters.Venue != nil {
		addCondition("venue = $%d", *filters.Venue)
	}
	if filters.StrategyTag != nil {
		addCondition("strategy_tag = $%d", *filters.StrategyTag)
	}
	if filters.FromDate != nil {
		addCondition("trade_date >= $%d", *filters.FromDate)
	}
	if filters.ToDate != nil {
		addCondition("trade_date <= $%d", *filters.ToDate)
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	// Count total matching records.
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM trades %s", whereClause)
	var total int
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count trades: %w", err)
	}

	// Fetch the page of results.
	limit := filters.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := filters.Offset
	if offset < 0 {
		offset = 0
	}

	dataQuery := fmt.Sprintf(
		"SELECT %s FROM trades %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d",
		tradeColumns, whereClause, argIdx, argIdx+1,
	)
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, dataQuery, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list trades: %w", err)
	}
	defer rows.Close()

	trades, err := scanTrades(rows)
	if err != nil {
		return nil, 0, err
	}

	return trades, total, nil
}

// UpsertTrade inserts or updates a trade within the given transaction.
// This is used to materialise the current state from the event store.
func (r *TradeRepository) UpsertTrade(ctx context.Context, tx pgx.Tx, trade *domain.Trade) error {
	query := `INSERT INTO trades (
		trade_id, external_trade_id, book_id, instrument_id, trade_status,
		direction, quantity, price, notional, trade_date, settlement_date,
		counterparty, venue, commission, fees, trader_id, strategy_tag, notes,
		version, latest_event_id, created_at, updated_at
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
		$11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22
	)
	ON CONFLICT (trade_id) DO UPDATE SET
		external_trade_id = EXCLUDED.external_trade_id,
		book_id           = EXCLUDED.book_id,
		instrument_id     = EXCLUDED.instrument_id,
		trade_status      = EXCLUDED.trade_status,
		direction         = EXCLUDED.direction,
		quantity          = EXCLUDED.quantity,
		price             = EXCLUDED.price,
		notional          = EXCLUDED.notional,
		trade_date        = EXCLUDED.trade_date,
		settlement_date   = EXCLUDED.settlement_date,
		counterparty      = EXCLUDED.counterparty,
		venue             = EXCLUDED.venue,
		commission        = EXCLUDED.commission,
		fees              = EXCLUDED.fees,
		trader_id         = EXCLUDED.trader_id,
		strategy_tag      = EXCLUDED.strategy_tag,
		notes             = EXCLUDED.notes,
		version           = EXCLUDED.version,
		latest_event_id   = EXCLUDED.latest_event_id,
		updated_at        = EXCLUDED.updated_at`

	_, err := tx.Exec(ctx, query,
		trade.TradeID,
		trade.ExternalTradeID,
		trade.BookID,
		trade.InstrumentID,
		trade.TradeStatus,
		trade.Direction,
		trade.Quantity.String(),
		trade.Price.String(),
		trade.Notional.String(),
		trade.TradeDate,
		trade.SettlementDate,
		trade.Counterparty,
		trade.Venue,
		trade.Commission.String(),
		trade.Fees.String(),
		trade.TraderID,
		trade.StrategyTag,
		trade.Notes,
		trade.Version,
		trade.LatestEventID,
		trade.CreatedAt,
		trade.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert trade: %w", err)
	}

	return nil
}
