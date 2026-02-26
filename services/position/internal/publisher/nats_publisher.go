package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/jupiter-trading/jupiter/services/position/internal/domain"
	"github.com/nats-io/nats.go"
)

// NATSPublisher publishes position update events to NATS JetStream.
type NATSPublisher struct {
	js     nats.JetStreamContext
	logger *slog.Logger
}

// NewNATSPublisher creates a new NATSPublisher. It ensures the "POSITIONS" stream
// exists, creating it if necessary.
func NewNATSPublisher(js nats.JetStreamContext, logger *slog.Logger) (*NATSPublisher, error) {
	// Ensure the POSITIONS stream exists.
	_, err := js.StreamInfo("POSITIONS")
	if err != nil {
		// Stream does not exist; create it.
		_, err = js.AddStream(&nats.StreamConfig{
			Name:     "POSITIONS",
			Subjects: []string{"position.>"},
			Storage:  nats.FileStorage,
		})
		if err != nil {
			return nil, fmt.Errorf("create POSITIONS stream: %w", err)
		}
		logger.Info("created NATS JetStream stream", "stream", "POSITIONS")
	}

	return &NATSPublisher{
		js:     js,
		logger: logger,
	}, nil
}

// PublishPositionUpdate publishes a position update event to NATS JetStream.
// The subject follows the pattern: position.updated.{book_id}
func (p *NATSPublisher) PublishPositionUpdate(ctx context.Context, position *domain.Position) error {
	subject := fmt.Sprintf("position.updated.%s", position.BookID.String())

	data, err := json.Marshal(position)
	if err != nil {
		return fmt.Errorf("marshal position update: %w", err)
	}

	ack, err := p.js.Publish(subject, data)
	if err != nil {
		return fmt.Errorf("publish to %s: %w", subject, err)
	}

	p.logger.Debug("published position update",
		"subject", subject,
		"stream", ack.Stream,
		"sequence", ack.Sequence,
		"position_id", position.PositionID.String(),
	)

	return nil
}
