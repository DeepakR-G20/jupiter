package service

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jupiter-trading/jupiter/services/trade/internal/domain"
	"github.com/shopspring/decimal"
)

// ValidateCreateTrade validates a CreateTradeRequest. Returns an error describing
// all validation failures, or nil if the request is valid.
func ValidateCreateTrade(req *domain.CreateTradeRequest) error {
	var errs []error

	if req.BookID == uuid.Nil {
		errs = append(errs, fmt.Errorf("book_id is required"))
	}
	if req.InstrumentID == uuid.Nil {
		errs = append(errs, fmt.Errorf("instrument_id is required"))
	}
	if !domain.ValidDirections[req.Direction] {
		errs = append(errs, fmt.Errorf("direction must be 'buy' or 'sell', got %q", req.Direction))
	}
	if req.Quantity.LessThanOrEqual(decimal.Zero) {
		errs = append(errs, fmt.Errorf("quantity must be positive"))
	}
	if req.Price.LessThan(decimal.Zero) {
		errs = append(errs, fmt.Errorf("price must be non-negative"))
	}
	if req.TradeDate.IsZero() {
		errs = append(errs, fmt.Errorf("trade_date is required"))
	}
	if req.Counterparty == "" {
		errs = append(errs, fmt.Errorf("counterparty is required"))
	}
	if req.TraderID == uuid.Nil {
		errs = append(errs, fmt.Errorf("trader_id is required"))
	}
	if req.ActorID == uuid.Nil {
		errs = append(errs, fmt.Errorf("actor_id is required"))
	}
	if req.Commission.LessThan(decimal.Zero) {
		errs = append(errs, fmt.Errorf("commission must be non-negative"))
	}
	if req.Fees.LessThan(decimal.Zero) {
		errs = append(errs, fmt.Errorf("fees must be non-negative"))
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// ValidateAmendTrade validates an AmendTradeRequest. Returns an error describing
// all validation failures, or nil if the request is valid.
func ValidateAmendTrade(req *domain.AmendTradeRequest) error {
	var errs []error

	if req.TradeID == uuid.Nil {
		errs = append(errs, fmt.Errorf("trade_id is required"))
	}
	if req.ActorID == uuid.Nil {
		errs = append(errs, fmt.Errorf("actor_id is required"))
	}
	if req.Reason == "" {
		errs = append(errs, fmt.Errorf("reason is required for amendments"))
	}

	// Validate optional fields if present.
	if req.Quantity != nil && req.Quantity.LessThanOrEqual(decimal.Zero) {
		errs = append(errs, fmt.Errorf("quantity must be positive"))
	}
	if req.Price != nil && req.Price.LessThan(decimal.Zero) {
		errs = append(errs, fmt.Errorf("price must be non-negative"))
	}
	if req.Commission != nil && req.Commission.LessThan(decimal.Zero) {
		errs = append(errs, fmt.Errorf("commission must be non-negative"))
	}
	if req.Fees != nil && req.Fees.LessThan(decimal.Zero) {
		errs = append(errs, fmt.Errorf("fees must be non-negative"))
	}

	// At least one field must be changed.
	hasChange := req.Quantity != nil ||
		req.Price != nil ||
		req.SettlementDate != nil ||
		req.Counterparty != nil ||
		req.Venue != nil ||
		req.Commission != nil ||
		req.Fees != nil ||
		req.StrategyTag != nil ||
		req.Notes != nil

	if !hasChange {
		errs = append(errs, fmt.Errorf("at least one field must be provided for amendment"))
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}
