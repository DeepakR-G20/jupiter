package websocket

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
)

// subjectMapping defines a mapping from a NATS subject pattern to a WebSocket
// channel name. Each entry results in a durable pull consumer on the JUPITER
// stream that forwards messages to connected WebSocket clients.
type subjectMapping struct {
	Subject string // NATS subject filter (e.g. "trade.>")
	Channel string // WebSocket channel name (e.g. "trades")
}

// defaultMappings defines the NATS-to-WebSocket channel mappings.
var defaultMappings = []subjectMapping{
	{Subject: "trade.>", Channel: ChannelTrades},
	{Subject: "position.>", Channel: ChannelPositions},
	{Subject: "risk.greeks.>", Channel: ChannelRiskGreeks},
	{Subject: "risk.pnl.>", Channel: ChannelRiskPnL},
	{Subject: "risk.var.>", Channel: ChannelRiskVaR},
	{Subject: "md.>", Channel: ChannelMarketData},
	{Subject: "recon.>", Channel: ChannelRecon},
}

// NATSSubscriber bridges NATS JetStream to the WebSocket hub, forwarding
// real-time events to connected frontend clients.
type NATSSubscriber struct {
	js     nats.JetStreamContext
	hub    *Hub
	logger *slog.Logger

	cancel context.CancelFunc
	wg     sync.WaitGroup
	subs   []*nats.Subscription
	mu     sync.Mutex
}

// NewNATSSubscriber creates a new NATS-to-WebSocket bridge.
func NewNATSSubscriber(js nats.JetStreamContext, hub *Hub, logger *slog.Logger) *NATSSubscriber {
	return &NATSSubscriber{
		js:     js,
		hub:    hub,
		logger: logger,
	}
}

// Start creates durable pull consumers for each subject mapping and spawns
// goroutines that fetch messages and broadcast them to the WebSocket hub.
// It blocks until all consumers are set up and returns any setup error.
func (s *NATSSubscriber) Start(ctx context.Context) error {
	ctx, s.cancel = context.WithCancel(ctx)

	// Ensure the JUPITER stream exists. If it was already created by the
	// publishing services this is a no-op; otherwise we create a minimal
	// stream definition so the gateway can start independently.
	if err := s.ensureStream(); err != nil {
		return fmt.Errorf("nats subscriber: ensure stream: %w", err)
	}

	for _, m := range defaultMappings {
		sub, err := s.subscribe(m)
		if err != nil {
			s.Stop()
			return fmt.Errorf("nats subscriber: subscribe %s: %w", m.Subject, err)
		}

		s.mu.Lock()
		s.subs = append(s.subs, sub)
		s.mu.Unlock()

		s.wg.Add(1)
		go s.consume(ctx, sub, m.Channel)
	}

	s.logger.Info("nats subscriber started",
		slog.Int("consumers", len(defaultMappings)),
	)
	return nil
}

// Stop drains all NATS subscriptions and waits for consumer goroutines to exit.
func (s *NATSSubscriber) Stop() {
	if s.cancel != nil {
		s.cancel()
	}

	s.mu.Lock()
	subs := s.subs
	s.subs = nil
	s.mu.Unlock()

	for _, sub := range subs {
		if err := sub.Drain(); err != nil {
			s.logger.Warn("nats subscriber: drain error",
				slog.String("error", err.Error()),
			)
		}
	}

	s.wg.Wait()
	s.logger.Info("nats subscriber stopped")
}

// ensureStream creates the JUPITER stream if it does not already exist.
func (s *NATSSubscriber) ensureStream() error {
	_, err := s.js.StreamInfo("JUPITER")
	if err == nil {
		return nil // stream already exists
	}

	// Collect all the subject prefixes we care about.
	subjects := make([]string, 0, len(defaultMappings))
	for _, m := range defaultMappings {
		subjects = append(subjects, m.Subject)
	}

	_, err = s.js.AddStream(&nats.StreamConfig{
		Name:      "JUPITER",
		Subjects:  subjects,
		Retention: nats.InterestPolicy,
		Storage:   nats.FileStorage,
	})
	if err != nil {
		return err
	}

	s.logger.Info("created JUPITER stream")
	return nil
}

// subscribe creates a durable pull consumer on the JUPITER stream filtered to
// the given subject pattern.
func (s *NATSSubscriber) subscribe(m subjectMapping) (*nats.Subscription, error) {
	consumerName := "gateway-ws-" + m.Channel

	sub, err := s.js.PullSubscribe(
		m.Subject,
		consumerName,
		nats.Bind("JUPITER", consumerName),
		nats.DeliverNew(),
		nats.AckExplicit(),
		nats.ManualAck(),
		nats.MaxDeliver(3),
	)
	if err != nil {
		// If Bind failed because the consumer does not yet exist, retry without
		// Bind so that nats.go creates the consumer automatically.
		sub, err = s.js.PullSubscribe(
			m.Subject,
			consumerName,
			nats.DeliverNew(),
			nats.AckExplicit(),
			nats.ManualAck(),
			nats.MaxDeliver(3),
		)
		if err != nil {
			return nil, err
		}
	}

	s.logger.Info("subscribed to NATS subject",
		slog.String("subject", m.Subject),
		slog.String("channel", m.Channel),
		slog.String("consumer", consumerName),
	)
	return sub, nil
}

// consume fetches messages from a pull subscription and publishes them to the
// WebSocket hub on the specified channel.
func (s *NATSSubscriber) consume(ctx context.Context, sub *nats.Subscription, channel string) {
	defer s.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Fetch a batch of messages with a short timeout so we can check
		// for context cancellation regularly.
		msgs, err := sub.Fetch(10, nats.MaxWait(500*time.Millisecond))
		if err != nil {
			// Timeout is expected when there are no messages.
			if err == nats.ErrTimeout || err == nats.ErrConnectionClosed {
				continue
			}
			// If the subscription was drained/unsubscribed, exit.
			if err == nats.ErrBadSubscription {
				return
			}
			s.logger.Warn("nats fetch error",
				slog.String("channel", channel),
				slog.String("error", err.Error()),
			)
			continue
		}

		for _, msg := range msgs {
			s.forward(msg, channel)

			if err := msg.Ack(); err != nil {
				s.logger.Warn("nats ack error",
					slog.String("channel", channel),
					slog.String("error", err.Error()),
				)
			}
		}
	}
}

// forward publishes a single NATS message to the WebSocket hub.
func (s *NATSSubscriber) forward(msg *nats.Msg, channel string) {
	// Attempt to parse the payload as JSON so it is embedded as a proper
	// JSON object in the WebSocket message rather than a string.
	var data any
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		// If the payload is not valid JSON, send it as a raw string.
		data = string(msg.Data)
	}

	wsMsg := Message{
		Type:    "update",
		Channel: channel,
		Data:    data,
	}

	s.hub.Publish(wsMsg)
}
