package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/jupiter-trading/jupiter/services/recon/internal/domain"
	"github.com/jupiter-trading/jupiter/services/recon/internal/publisher"
	"github.com/jupiter-trading/jupiter/services/recon/internal/repository"
)

// quantityThreshold is the minimum absolute difference in quantity
// before a break is raised. This avoids false positives from floating-point
// rounding discrepancies.
var quantityThreshold = decimal.NewFromFloat(0.00001)

// ReconService implements the core reconciliation business logic.
type ReconService struct {
	repo      *repository.ReconRepository
	publisher *publisher.NATSPublisher
	logger    *slog.Logger
}

// NewReconService creates a new ReconService.
func NewReconService(
	repo *repository.ReconRepository,
	pub *publisher.NATSPublisher,
	logger *slog.Logger,
) *ReconService {
	return &ReconService{
		repo:      repo,
		publisher: pub,
		logger:    logger,
	}
}

// RunRecon performs a full reconciliation for the given exchange.
//
// Steps:
//  1. Creates a ReconRun record in "running" state.
//  2. Fetches internal positions from PostgreSQL (positions + instruments).
//  3. Fetches external positions (simulated mock data for now).
//  4. Compares quantities; creates a Break for any mismatch beyond threshold.
//  5. Detects positions missing on either side.
//  6. Updates the run with totals and marks it completed.
//  7. Publishes recon.completed.{exchange} to NATS.
func (s *ReconService) RunRecon(ctx context.Context, exchange string) (*domain.ReconRun, error) {
	if exchange == "" {
		return nil, fmt.Errorf("exchange is required")
	}

	now := time.Now().UTC()
	run := &domain.ReconRun{
		RunID:     uuid.New(),
		Exchange:  exchange,
		Status:    domain.RunStatusRunning,
		StartedAt: now,
	}

	if err := s.repo.CreateRun(ctx, run); err != nil {
		return nil, fmt.Errorf("create recon run: %w", err)
	}

	s.logger.Info("recon run started",
		"run_id", run.RunID.String(),
		"exchange", exchange,
	)

	// Fetch internal positions from the database.
	internalPositions, err := s.repo.GetInternalPositions(ctx, exchange)
	if err != nil {
		s.failRun(ctx, run, err)
		return nil, fmt.Errorf("fetch internal positions: %w", err)
	}

	// Fetch external positions (simulated).
	externalPositions := s.fetchExternalPositions(exchange, internalPositions)

	// Build lookup maps for comparison.
	internalMap := make(map[string]domain.InternalPosition, len(internalPositions))
	for _, ip := range internalPositions {
		internalMap[ip.InstrumentSymbol] = ip
	}

	externalMap := make(map[string]domain.ExternalPosition, len(externalPositions))
	for _, ep := range externalPositions {
		externalMap[ep.InstrumentSymbol] = ep
	}

	var breaksFound int
	var positionsMatched int

	// Compare internal positions against external.
	for symbol, internal := range internalMap {
		external, exists := externalMap[symbol]
		if !exists {
			// Position exists internally but not on exchange.
			brk := s.newBreak(run, exchange, symbol, domain.BreakTypeMissingExternal,
				internal.NetQuantity, decimal.Zero, internal.NetQuantity,
				internal.AvgEntryPrice, decimal.Zero,
			)
			if err := s.createAndPublishBreak(ctx, brk); err != nil {
				s.logger.Error("failed to create break", "error", err, "symbol", symbol)
			}
			breaksFound++
			continue
		}

		// Both sides have the position; compare quantities.
		qtyDiff := internal.NetQuantity.Sub(external.Quantity)
		if qtyDiff.Abs().GreaterThan(quantityThreshold) {
			brk := s.newBreak(run, exchange, symbol, domain.BreakTypeQuantityMismatch,
				internal.NetQuantity, external.Quantity, qtyDiff,
				internal.AvgEntryPrice, external.Price,
			)
			if err := s.createAndPublishBreak(ctx, brk); err != nil {
				s.logger.Error("failed to create break", "error", err, "symbol", symbol)
			}
			breaksFound++
		} else {
			positionsMatched++
		}
	}

	// Detect positions present on the exchange but missing internally.
	for symbol, external := range externalMap {
		if _, exists := internalMap[symbol]; !exists {
			brk := s.newBreak(run, exchange, symbol, domain.BreakTypeMissingInternal,
				decimal.Zero, external.Quantity, external.Quantity.Neg(),
				decimal.Zero, external.Price,
			)
			if err := s.createAndPublishBreak(ctx, brk); err != nil {
				s.logger.Error("failed to create break", "error", err, "symbol", symbol)
			}
			breaksFound++
		}
	}

	// Update run with results.
	completedAt := time.Now().UTC()
	run.BreaksFound = breaksFound
	run.PositionsMatched = positionsMatched
	run.Status = domain.RunStatusCompleted
	run.CompletedAt = &completedAt

	if err := s.repo.UpdateRun(ctx, run); err != nil {
		return nil, fmt.Errorf("update recon run: %w", err)
	}

	// Publish completion event.
	go func() {
		if pubErr := s.publisher.PublishReconCompleted(context.Background(), run); pubErr != nil {
			s.logger.Error("failed to publish recon.completed event",
				"run_id", run.RunID.String(),
				"error", pubErr,
			)
		}
	}()

	s.logger.Info("recon run completed",
		"run_id", run.RunID.String(),
		"exchange", exchange,
		"breaks_found", breaksFound,
		"positions_matched", positionsMatched,
	)

	return run, nil
}

// ResolveBreak marks a break as resolved with the given resolution text.
func (s *ReconService) ResolveBreak(ctx context.Context, breakID uuid.UUID, resolution, resolvedBy string) (*domain.Break, error) {
	brk, err := s.repo.GetBreak(ctx, breakID)
	if err != nil {
		return nil, fmt.Errorf("get break: %w", err)
	}
	if brk == nil {
		return nil, fmt.Errorf("break %s not found", breakID)
	}

	if brk.Status == domain.BreakStatusResolved {
		return nil, fmt.Errorf("break %s is already resolved", breakID)
	}

	now := time.Now().UTC()
	brk.Status = domain.BreakStatusResolved
	brk.Resolution = resolution
	brk.ResolvedBy = resolvedBy
	brk.ResolvedAt = &now

	if err := s.repo.UpdateBreak(ctx, brk); err != nil {
		return nil, fmt.Errorf("update break: %w", err)
	}

	s.logger.Info("break resolved",
		"break_id", breakID.String(),
		"resolution", resolution,
		"resolved_by", resolvedBy,
	)

	return brk, nil
}

// GetBreaks retrieves breaks with optional filtering.
func (s *ReconService) GetBreaks(ctx context.Context, status, exchange string) ([]domain.Break, error) {
	breaks, err := s.repo.GetBreaks(ctx, status, exchange)
	if err != nil {
		return nil, fmt.Errorf("get breaks: %w", err)
	}
	return breaks, nil
}

// GetBreak retrieves a single break by ID.
func (s *ReconService) GetBreak(ctx context.Context, breakID uuid.UUID) (*domain.Break, error) {
	brk, err := s.repo.GetBreak(ctx, breakID)
	if err != nil {
		return nil, fmt.Errorf("get break: %w", err)
	}
	return brk, nil
}

// GetReconStatus returns the aggregated reconciliation status.
func (s *ReconService) GetReconStatus(ctx context.Context) (*time.Time, int, int, []domain.ExchangeReconStatus, error) {
	return s.repo.GetReconStatus(ctx)
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// newBreak creates a new Break domain object with common fields pre-filled.
func (s *ReconService) newBreak(
	run *domain.ReconRun,
	exchange, symbol, breakType string,
	internalQty, externalQty, qtyDiff decimal.Decimal,
	internalPrice, externalPrice decimal.Decimal,
) *domain.Break {
	return &domain.Break{
		BreakID:          uuid.New(),
		RunID:            run.RunID,
		Exchange:         exchange,
		InstrumentSymbol: symbol,
		BreakType:        breakType,
		InternalQuantity: internalQty,
		ExternalQuantity: externalQty,
		QuantityDiff:     qtyDiff,
		InternalPrice:    internalPrice,
		ExternalPrice:    externalPrice,
		Status:           domain.BreakStatusOpen,
		DetectedAt:       time.Now().UTC(),
	}
}

// createAndPublishBreak persists a break and publishes a detection event.
func (s *ReconService) createAndPublishBreak(ctx context.Context, brk *domain.Break) error {
	if err := s.repo.CreateBreak(ctx, brk); err != nil {
		return fmt.Errorf("create break: %w", err)
	}

	go func() {
		if pubErr := s.publisher.PublishBreakDetected(context.Background(), brk); pubErr != nil {
			s.logger.Error("failed to publish recon.break.detected event",
				"break_id", brk.BreakID.String(),
				"error", pubErr,
			)
		}
	}()

	return nil
}

// failRun marks a run as failed when an unrecoverable error occurs.
func (s *ReconService) failRun(ctx context.Context, run *domain.ReconRun, cause error) {
	now := time.Now().UTC()
	run.Status = domain.RunStatusFailed
	run.CompletedAt = &now

	if err := s.repo.UpdateRun(ctx, run); err != nil {
		s.logger.Error("failed to mark run as failed",
			"run_id", run.RunID.String(),
			"original_error", cause,
			"update_error", err,
		)
	}
}

// fetchExternalPositions returns simulated exchange positions for known instruments.
// In production this would call the exchange API. For now it returns mock data that
// slightly varies from internal positions to exercise the reconciliation logic.
func (s *ReconService) fetchExternalPositions(exchange string, internalPositions []domain.InternalPosition) []domain.ExternalPosition {
	positions := make([]domain.ExternalPosition, 0, len(internalPositions))

	for _, ip := range internalPositions {
		// Simulate the exchange reporting the same positions.
		// In a real implementation this would be replaced with an exchange API call.
		positions = append(positions, domain.ExternalPosition{
			InstrumentSymbol: ip.InstrumentSymbol,
			Exchange:         exchange,
			Quantity:         ip.NetQuantity,
			Price:            ip.AvgEntryPrice,
		})
	}

	return positions
}
