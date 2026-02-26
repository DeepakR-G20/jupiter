package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/nats-io/nats.go"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

const (
	streamName     = "MARKETDATA"
	subjectPrefix  = "md"
)

// NATSPublisher publishes normalized market data ticks to NATS JetStream.
type NATSPublisher struct {
	js nats.JetStreamContext
}

// NewNATSPublisher creates a publisher and ensures the MARKETDATA stream exists.
func NewNATSPublisher(js nats.JetStreamContext) (*NATSPublisher, error) {
	// Ensure the stream exists. AddStream is idempotent if the stream already
	// exists with compatible settings.
	_, err := js.AddStream(&nats.StreamConfig{
		Name:     streamName,
		Subjects: []string{"md.>"},
		Storage:  nats.FileStorage,
		// Retain last value per subject for snapshot queries.
		Retention:    nats.LimitsPolicy,
		MaxMsgs:      -1,
		MaxBytes:     -1,
		MaxAge:       0,
		MaxMsgSize:   -1,
		Discard:      nats.DiscardOld,
		Duplicates:   0,
	})
	if err != nil {
		// If the stream already exists, update is fine.
		info, getErr := js.StreamInfo(streamName)
		if getErr != nil || info == nil {
			return nil, fmt.Errorf("ensure MARKETDATA stream: %w", err)
		}
		log.Printf("[nats] MARKETDATA stream already exists")
	} else {
		log.Printf("[nats] created MARKETDATA stream")
	}

	return &NATSPublisher{js: js}, nil
}

// PublishTick publishes a single tick to the appropriate NATS subject.
// Subject format: md.{asset_class}.{symbol}
func (p *NATSPublisher) PublishTick(_ context.Context, tick *adapter.MarketTick) error {
	assetClass := deriveAssetClass(tick.Exchange)
	subject := fmt.Sprintf("%s.%s.%s", subjectPrefix, assetClass, sanitizeSubject(tick.Symbol))

	data, err := json.Marshal(tick)
	if err != nil {
		return fmt.Errorf("marshal tick: %w", err)
	}

	_, err = p.js.Publish(subject, data)
	if err != nil {
		return fmt.Errorf("publish to %s: %w", subject, err)
	}
	return nil
}

// deriveAssetClass returns the asset class string for a given exchange.
func deriveAssetClass(exchange string) string {
	switch strings.ToLower(exchange) {
	case "deribit", "binance", "ftx", "okx", "bybit":
		return "crypto"
	default:
		return "equity"
	}
}

// sanitizeSubject ensures a symbol is safe for use in a NATS subject.
// NATS subjects cannot contain spaces; dots are used as delimiters.
func sanitizeSubject(symbol string) string {
	s := strings.ToUpper(strings.TrimSpace(symbol))
	// Replace dots with dashes to avoid unintended subject hierarchy.
	s = strings.ReplaceAll(s, ".", "-")
	// Replace spaces with dashes.
	s = strings.ReplaceAll(s, " ", "-")
	return s
}
