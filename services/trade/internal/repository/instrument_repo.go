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

// InstrumentRepository handles persistence of instrument records.
type InstrumentRepository struct {
	pool *pgxpool.Pool
}

// NewInstrumentRepository creates a new InstrumentRepository.
func NewInstrumentRepository(pool *pgxpool.Pool) *InstrumentRepository {
	return &InstrumentRepository{pool: pool}
}

const instrumentColumns = `instrument_id, symbol, underlying, asset_class, instrument_type,
	option_type, strike, expiry, exercise_style, delivery_date, contract_size,
	settlement_ccy, quote_ccy, base_ccy, exchange, exchange_symbol,
	tick_size, lot_size, min_order_size, is_active, created_at, updated_at`

// scanInstrument scans a single row into an Instrument domain object.
func scanInstrument(row pgx.Row) (*domain.Instrument, error) {
	var i domain.Instrument
	var contractSize string
	var strike, tickSize, lotSize, minOrderSize *string

	err := row.Scan(
		&i.InstrumentID,
		&i.Symbol,
		&i.Underlying,
		&i.AssetClass,
		&i.InstrumentType,
		&i.OptionType,
		&strike,
		&i.Expiry,
		&i.ExerciseStyle,
		&i.DeliveryDate,
		&contractSize,
		&i.SettlementCcy,
		&i.QuoteCcy,
		&i.BaseCcy,
		&i.Exchange,
		&i.ExchangeSymbol,
		&tickSize,
		&lotSize,
		&minOrderSize,
		&i.IsActive,
		&i.CreatedAt,
		&i.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	i.ContractSize, _ = decimal.NewFromString(contractSize)
	if strike != nil {
		d, _ := decimal.NewFromString(*strike)
		i.Strike = &d
	}
	if tickSize != nil {
		d, _ := decimal.NewFromString(*tickSize)
		i.TickSize = &d
	}
	if lotSize != nil {
		d, _ := decimal.NewFromString(*lotSize)
		i.LotSize = &d
	}
	if minOrderSize != nil {
		d, _ := decimal.NewFromString(*minOrderSize)
		i.MinOrderSize = &d
	}

	return &i, nil
}

// scanInstruments scans multiple rows into a slice of Instrument domain objects.
func scanInstruments(rows pgx.Rows) ([]domain.Instrument, error) {
	var instruments []domain.Instrument
	for rows.Next() {
		var i domain.Instrument
		var contractSize string
		var strike, tickSize, lotSize, minOrderSize *string

		err := rows.Scan(
			&i.InstrumentID,
			&i.Symbol,
			&i.Underlying,
			&i.AssetClass,
			&i.InstrumentType,
			&i.OptionType,
			&strike,
			&i.Expiry,
			&i.ExerciseStyle,
			&i.DeliveryDate,
			&contractSize,
			&i.SettlementCcy,
			&i.QuoteCcy,
			&i.BaseCcy,
			&i.Exchange,
			&i.ExchangeSymbol,
			&tickSize,
			&lotSize,
			&minOrderSize,
			&i.IsActive,
			&i.CreatedAt,
			&i.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan instrument row: %w", err)
		}

		i.ContractSize, _ = decimal.NewFromString(contractSize)
		if strike != nil {
			d, _ := decimal.NewFromString(*strike)
			i.Strike = &d
		}
		if tickSize != nil {
			d, _ := decimal.NewFromString(*tickSize)
			i.TickSize = &d
		}
		if lotSize != nil {
			d, _ := decimal.NewFromString(*lotSize)
			i.LotSize = &d
		}
		if minOrderSize != nil {
			d, _ := decimal.NewFromString(*minOrderSize)
			i.MinOrderSize = &d
		}

		instruments = append(instruments, i)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate instrument rows: %w", err)
	}

	return instruments, nil
}

// GetByID retrieves an instrument by its unique identifier.
func (r *InstrumentRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Instrument, error) {
	query := fmt.Sprintf(`SELECT %s FROM instruments WHERE instrument_id = $1`, instrumentColumns)
	row := r.pool.QueryRow(ctx, query, id)

	inst, err := scanInstrument(row)
	if err != nil {
		return nil, fmt.Errorf("get instrument by id: %w", err)
	}
	return inst, nil
}

// GetBySymbol retrieves an instrument by its symbol.
func (r *InstrumentRepository) GetBySymbol(ctx context.Context, symbol string) (*domain.Instrument, error) {
	query := fmt.Sprintf(`SELECT %s FROM instruments WHERE symbol = $1`, instrumentColumns)
	row := r.pool.QueryRow(ctx, query, symbol)

	inst, err := scanInstrument(row)
	if err != nil {
		return nil, fmt.Errorf("get instrument by symbol: %w", err)
	}
	return inst, nil
}

// ListInstruments retrieves instruments matching the given filters, returning results and total count.
func (r *InstrumentRepository) ListInstruments(ctx context.Context, filters domain.InstrumentFilter) ([]domain.Instrument, int, error) {
	var conditions []string
	var args []interface{}
	argIdx := 1

	addCondition := func(clause string, val interface{}) {
		conditions = append(conditions, fmt.Sprintf(clause, argIdx))
		args = append(args, val)
		argIdx++
	}

	if filters.AssetClass != nil {
		addCondition("asset_class = $%d", *filters.AssetClass)
	}
	if filters.InstrumentType != nil {
		addCondition("instrument_type = $%d", *filters.InstrumentType)
	}
	if filters.Exchange != nil {
		addCondition("exchange = $%d", *filters.Exchange)
	}
	if filters.IsActive != nil {
		addCondition("is_active = $%d", *filters.IsActive)
	}
	if filters.Underlying != nil {
		addCondition("underlying = $%d", *filters.Underlying)
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	// Count total matching records.
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM instruments %s", whereClause)
	var total int
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count instruments: %w", err)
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
		"SELECT %s FROM instruments %s ORDER BY symbol ASC LIMIT $%d OFFSET $%d",
		instrumentColumns, whereClause, argIdx, argIdx+1,
	)
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, dataQuery, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list instruments: %w", err)
	}
	defer rows.Close()

	instruments, err := scanInstruments(rows)
	if err != nil {
		return nil, 0, err
	}

	return instruments, total, nil
}

// CreateInstrument inserts a new instrument record.
func (r *InstrumentRepository) CreateInstrument(ctx context.Context, inst *domain.Instrument) error {
	query := fmt.Sprintf(`INSERT INTO instruments (%s) VALUES (
		$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
		$11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22
	)`, instrumentColumns)

	var strike, tickSize, lotSize, minOrderSize *string
	if inst.Strike != nil {
		s := inst.Strike.String()
		strike = &s
	}
	if inst.TickSize != nil {
		s := inst.TickSize.String()
		tickSize = &s
	}
	if inst.LotSize != nil {
		s := inst.LotSize.String()
		lotSize = &s
	}
	if inst.MinOrderSize != nil {
		s := inst.MinOrderSize.String()
		minOrderSize = &s
	}

	_, err := r.pool.Exec(ctx, query,
		inst.InstrumentID,
		inst.Symbol,
		inst.Underlying,
		inst.AssetClass,
		inst.InstrumentType,
		inst.OptionType,
		strike,
		inst.Expiry,
		inst.ExerciseStyle,
		inst.DeliveryDate,
		inst.ContractSize.String(),
		inst.SettlementCcy,
		inst.QuoteCcy,
		inst.BaseCcy,
		inst.Exchange,
		inst.ExchangeSymbol,
		tickSize,
		lotSize,
		minOrderSize,
		inst.IsActive,
		inst.CreatedAt,
		inst.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create instrument: %w", err)
	}

	return nil
}
