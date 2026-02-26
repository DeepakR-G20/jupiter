package publisher

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
)

// NATSPublisher publishes trade events to NATS JetStream.
type NATSPublisher struct {
	js     nats.JetStreamContext
	logger *slog.Logger
}

// NewNATSPublisher creates a new NATSPublisher. It ensures the "TRADES" stream
// exists, creating it if necessary.
func NewNATSPublisher(js nats.JetStreamContext, logger *slog.Logger) (*NATSPublisher, error) {
	// Ensure the TRADES stream exists.
	_, err := js.StreamInfo("TRADES")
	if err != nil {
		// Stream does not exist; create it.
		_, err = js.AddStream(&nats.StreamConfig{
			Name:     "TRADES",
			Subjects: []string{"trade.>"},
			Storage:  nats.FileStorage,
		})
		if err != nil {
			return nil, fmt.Errorf("create TRADES stream: %w", err)
		}
		logger.Info("created NATS JetStream stream", "stream", "TRADES")
	}

	return &NATSPublisher{
		js:     js,
		logger: logger,
	}, nil
}

// PublishTradeEvent publishes a trade event to the appropriate NATS subject.
// The subject matches the event type (e.g. "trade.created", "trade.amended").
func (p *NATSPublisher) PublishTradeEvent(ctx context.Context, eventType string, data []byte) error {
	subject := eventType

	ack, err := p.js.Publish(subject, data)
	if err != nil {
		return fmt.Errorf("publish to %s: %w", subject, err)
	}

	p.logger.Debug("published trade event",
		"subject", subject,
		"stream", ack.Stream,
		"sequence", ack.Sequence,
	)

	return nil
}
