package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"

	"github.com/jupiter-trading/jupiter/services/recon/internal/domain"
)

// NATSPublisher publishes reconciliation events to NATS JetStream.
type NATSPublisher struct {
	js     nats.JetStreamContext
	logger *slog.Logger
}

// NewNATSPublisher creates a new NATSPublisher. It ensures the "RECON" stream
// exists, creating it if necessary.
func NewNATSPublisher(js nats.JetStreamContext, logger *slog.Logger) (*NATSPublisher, error) {
	_, err := js.StreamInfo("RECON")
	if err != nil {
		// Stream does not exist; create it.
		_, err = js.AddStream(&nats.StreamConfig{
			Name:     "RECON",
			Subjects: []string{"recon.>"},
			Storage:  nats.FileStorage,
		})
		if err != nil {
			return nil, fmt.Errorf("create RECON stream: %w", err)
		}
		logger.Info("created NATS JetStream stream", "stream", "RECON")
	}

	return &NATSPublisher{
		js:     js,
		logger: logger,
	}, nil
}

// reconCompletedEvent is the payload published when a recon run finishes.
type reconCompletedEvent struct {
	RunID            string `json:"run_id"`
	Exchange         string `json:"exchange"`
	BreaksFound      int    `json:"breaks_found"`
	PositionsMatched int    `json:"positions_matched"`
	Status           string `json:"status"`
	CompletedAt      string `json:"completed_at,omitempty"`
}

// breakDetectedEvent is the payload published when a new break is found.
type breakDetectedEvent struct {
	BreakID          string `json:"break_id"`
	RunID            string `json:"run_id"`
	Exchange         string `json:"exchange"`
	InstrumentSymbol string `json:"instrument_symbol"`
	BreakType        string `json:"break_type"`
	QuantityDiff     string `json:"quantity_diff"`
	Status           string `json:"status"`
}

// PublishReconCompleted publishes a recon.completed.{exchange} event when a
// reconciliation run finishes.
func (p *NATSPublisher) PublishReconCompleted(ctx context.Context, run *domain.ReconRun) error {
	subject := fmt.Sprintf("recon.completed.%s", run.Exchange)

	evt := reconCompletedEvent{
		RunID:            run.RunID.String(),
		Exchange:         run.Exchange,
		BreaksFound:      run.BreaksFound,
		PositionsMatched: run.PositionsMatched,
		Status:           run.Status,
	}
	if run.CompletedAt != nil {
		evt.CompletedAt = run.CompletedAt.Format("2006-01-02T15:04:05Z")
	}

	data, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("marshal recon completed event: %w", err)
	}

	ack, err := p.js.Publish(subject, data)
	if err != nil {
		return fmt.Errorf("publish to %s: %w", subject, err)
	}

	p.logger.Debug("published recon completed event",
		"subject", subject,
		"stream", ack.Stream,
		"sequence", ack.Sequence,
		"run_id", run.RunID.String(),
	)

	return nil
}

// PublishBreakDetected publishes a recon.break.detected event when a new
// break is found during reconciliation.
func (p *NATSPublisher) PublishBreakDetected(ctx context.Context, brk *domain.Break) error {
	subject := "recon.break.detected"

	evt := breakDetectedEvent{
		BreakID:          brk.BreakID.String(),
		RunID:            brk.RunID.String(),
		Exchange:         brk.Exchange,
		InstrumentSymbol: brk.InstrumentSymbol,
		BreakType:        brk.BreakType,
		QuantityDiff:     brk.QuantityDiff.String(),
		Status:           brk.Status,
	}

	data, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("marshal break detected event: %w", err)
	}

	ack, err := p.js.Publish(subject, data)
	if err != nil {
		return fmt.Errorf("publish to %s: %w", subject, err)
	}

	p.logger.Debug("published break detected event",
		"subject", subject,
		"stream", ack.Stream,
		"sequence", ack.Sequence,
		"break_id", brk.BreakID.String(),
	)

	return nil
}
