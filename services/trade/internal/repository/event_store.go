package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jupiter-trading/jupiter/services/trade/internal/domain"
)

// EventStore handles persistence and retrieval of trade events.
type EventStore struct {
	pool *pgxpool.Pool
}

// NewEventStore creates a new EventStore.
func NewEventStore(pool *pgxpool.Pool) *EventStore {
	return &EventStore{pool: pool}
}

const eventColumns = `event_id, trade_id, event_type, event_version, payload, diff, actor_id, actor_ip, reason, created_at`

// scanEvent scans a single row into a TradeEvent.
func scanEvent(row pgx.Row) (*domain.TradeEvent, error) {
	var e domain.TradeEvent
	err := row.Scan(
		&e.EventID,
		&e.TradeID,
		&e.EventType,
		&e.EventVersion,
		&e.Payload,
		&e.Diff,
		&e.ActorID,
		&e.ActorIP,
		&e.Reason,
		&e.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// scanEvents scans multiple rows into a slice of TradeEvent.
func scanEvents(rows pgx.Rows) ([]domain.TradeEvent, error) {
	var events []domain.TradeEvent
	for rows.Next() {
		var e domain.TradeEvent
		err := rows.Scan(
			&e.EventID,
			&e.TradeID,
			&e.EventType,
			&e.EventVersion,
			&e.Payload,
			&e.Diff,
			&e.ActorID,
			&e.ActorIP,
			&e.Reason,
			&e.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan event row: %w", err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate event rows: %w", err)
	}
	return events, nil
}

// AppendEvent inserts a new trade event within the given transaction.
// Events are immutable and append-only.
func (s *EventStore) AppendEvent(ctx context.Context, tx pgx.Tx, event *domain.TradeEvent) error {
	query := fmt.Sprintf(`INSERT INTO trade_events (%s) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, eventColumns)

	_, err := tx.Exec(ctx, query,
		event.EventID,
		event.TradeID,
		event.EventType,
		event.EventVersion,
		event.Payload,
		event.Diff,
		event.ActorID,
		event.ActorIP,
		event.Reason,
		event.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	return nil
}

// GetEventsForTrade retrieves all events for a given trade, ordered by version.
func (s *EventStore) GetEventsForTrade(ctx context.Context, tradeID uuid.UUID) ([]domain.TradeEvent, error) {
	query := fmt.Sprintf(
		`SELECT %s FROM trade_events WHERE trade_id = $1 ORDER BY event_version ASC`,
		eventColumns,
	)

	rows, err := s.pool.Query(ctx, query, tradeID)
	if err != nil {
		return nil, fmt.Errorf("get events for trade: %w", err)
	}
	defer rows.Close()

	return scanEvents(rows)
}

// GetEventsAfter retrieves all events created after the given timestamp, ordered chronologically.
func (s *EventStore) GetEventsAfter(ctx context.Context, timestamp time.Time) ([]domain.TradeEvent, error) {
	query := fmt.Sprintf(
		`SELECT %s FROM trade_events WHERE created_at > $1 ORDER BY created_at ASC`,
		eventColumns,
	)

	rows, err := s.pool.Query(ctx, query, timestamp)
	if err != nil {
		return nil, fmt.Errorf("get events after timestamp: %w", err)
	}
	defer rows.Close()

	return scanEvents(rows)
}
