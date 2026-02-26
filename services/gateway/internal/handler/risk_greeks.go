package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RiskGreeksHandler computes Greeks for booked trades by:
//  1. Aggregating net positions from the trades table
//  2. Joining with instrument details (strike, expiry, option_type, underlying)
//  3. Calling the risk engine /api/v1/risk/price for each option position
//  4. Returning the aggregated result in the GreeksResponse format
type RiskGreeksHandler struct {
	pool          *pgxpool.Pool
	riskEngineURL string
	httpClient    *http.Client
	logger        *slog.Logger
}

func NewRiskGreeksHandler(pool *pgxpool.Pool, riskEngineURL string, logger *slog.Logger) *RiskGreeksHandler {
	return &RiskGreeksHandler{
		pool:          pool,
		riskEngineURL: riskEngineURL,
		httpClient:    defaultProxyClient(),
		logger:        logger,
	}
}

// Spot price defaults for common underlyings.
var spotDefaults = map[string]float64{
	"BTC": 68000.0, "ETH": 3500.0, "SOL": 145.0,
	"AAPL": 175.0, "MSFT": 420.0, "GOOGL": 155.0, "AMZN": 185.0,
	"NVDA": 880.0, "META": 500.0, "TSLA": 175.0,
	"SPY": 520.0, "QQQ": 445.0,
	"ES": 5250.0, "NQ": 18500.0,
	"GC": 2350.0, "SI": 28.0, "CL": 78.0,
	"EURUSD": 1.085, "GBPUSD": 1.27, "USDJPY": 150.0,
}

type positionRow struct {
	InstrumentID   string
	Symbol         string
	Underlying     string
	InstrumentType string
	OptionType     *string
	Strike         *float64
	Expiry         *time.Time
	NetQty         float64
	AvgPrice       float64
	Direction      string
}

type positionGreeksDTO struct {
	InstrumentID string  `json:"instrument_id"`
	Symbol       string  `json:"symbol"`
	Quantity     float64 `json:"quantity"`
	Delta        float64 `json:"delta"`
	Gamma        float64 `json:"gamma"`
	Vega         float64 `json:"vega"`
	Theta        float64 `json:"theta"`
	Rho          float64 `json:"rho"`
	Price        float64 `json:"price"`
	ModelUsed    string  `json:"model_used"`
}

type aggregateGreeksDTO struct {
	TotalDelta float64 `json:"total_delta"`
	TotalGamma float64 `json:"total_gamma"`
	TotalVega  float64 `json:"total_vega"`
	TotalTheta float64 `json:"total_theta"`
	TotalRho   float64 `json:"total_rho"`
	TotalPnL   float64 `json:"total_pnl"`
}

type greeksResponseDTO struct {
	BookID     string              `json:"book_id"`
	Positions  []positionGreeksDTO `json:"positions"`
	Aggregate  aggregateGreeksDTO  `json:"aggregate"`
	ComputedAt string              `json:"computed_at"`
}

// loadPositions loads aggregated net positions from the trades table.
func (h *RiskGreeksHandler) loadPositions(ctx context.Context, bookID string) ([]positionRow, error) {
	query := `
		SELECT
			t.instrument_id, i.symbol, i.underlying, i.instrument_type,
			i.option_type, i.strike, i.expiry,
			SUM(CASE WHEN UPPER(t.direction) = 'BUY' THEN t.quantity ELSE -t.quantity END) as net_qty,
			CASE WHEN SUM(CASE WHEN UPPER(t.direction) = 'BUY' THEN t.quantity ELSE 0 END) > 0
				THEN SUM(CASE WHEN UPPER(t.direction) = 'BUY' THEN t.quantity * t.price ELSE 0 END)
					/ NULLIF(SUM(CASE WHEN UPPER(t.direction) = 'BUY' THEN t.quantity ELSE 0 END), 0)
				ELSE SUM(t.quantity * t.price) / NULLIF(SUM(t.quantity), 0)
			END as avg_price
		FROM trades t
		JOIN instruments i ON t.instrument_id = i.instrument_id
		WHERE t.trade_status IN ('live', 'amended')`

	args := []any{}
	argN := 1
	if bookID != "" && bookID != "all" {
		query += fmt.Sprintf(" AND t.book_id = $%d", argN)
		args = append(args, bookID)
		argN++
	}

	query += ` GROUP BY t.instrument_id, i.symbol, i.underlying, i.instrument_type, i.option_type, i.strike, i.expiry
		HAVING SUM(CASE WHEN UPPER(t.direction) = 'BUY' THEN t.quantity ELSE -t.quantity END) != 0`

	rows, err := h.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var positions []positionRow
	for rows.Next() {
		var p positionRow
		var avgPrice *float64
		if err := rows.Scan(
			&p.InstrumentID, &p.Symbol, &p.Underlying, &p.InstrumentType,
			&p.OptionType, &p.Strike, &p.Expiry, &p.NetQty, &avgPrice,
		); err != nil {
			h.logger.Error("scan position row failed", slog.String("error", err.Error()))
			continue
		}
		if avgPrice != nil {
			p.AvgPrice = *avgPrice
		}
		positions = append(positions, p)
	}
	return positions, nil
}

// GetGreeks handles GET /api/v1/risk/greeks/{bookId}.
func (h *RiskGreeksHandler) GetGreeks(w http.ResponseWriter, r *http.Request) {
	bookID := chi.URLParam(r, "bookId")

	positions, err := h.loadPositions(r.Context(), bookID)
	if err != nil {
		h.logger.Error("risk greeks query failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query positions")
		return
	}

	// Price each position.
	now := time.Now().UTC()
	posGreeks := make([]positionGreeksDTO, 0, len(positions))
	var agg aggregateGreeksDTO

	for _, pos := range positions {
		pg := positionGreeksDTO{
			InstrumentID: pos.InstrumentID,
			Symbol:       pos.Symbol,
			Quantity:     pos.NetQty,
		}

		if pos.InstrumentType == "option" && pos.Strike != nil && pos.Expiry != nil {
			// Compute time to expiry in years.
			tte := pos.Expiry.Sub(now).Hours() / (24 * 365.25)
			if tte < 0.001 {
				tte = 0.001 // prevent zero/negative
			}

			spot := spotDefaults[pos.Underlying]
			if spot == 0 {
				spot = pos.AvgPrice // fallback
			}

			optType := "call"
			if pos.OptionType != nil {
				optType = *pos.OptionType
			}

			// Call risk engine for pricing.
			priceReq := map[string]any{
				"instrument_type": "option",
				"option_type":     optType,
				"spot":            spot,
				"strike":          *pos.Strike,
				"time_to_expiry":  tte,
				"volatility":      0.80,
				"risk_free_rate":  0.05,
				"notional":        math.Abs(pos.NetQty),
				"model_name":      "black_scholes",
			}

			priceResult, err := h.callRiskPrice(priceReq)
			if err != nil {
				h.logger.Error("risk engine price call failed",
					slog.String("symbol", pos.Symbol),
					slog.String("error", err.Error()))
				// Still include position but with zero Greeks.
			} else {
				sign := 1.0
				if pos.NetQty < 0 {
					sign = -1.0
				}
				qty := math.Abs(pos.NetQty)

				pg.Price = priceResult.Price
				pg.Delta = priceResult.Delta * qty * sign
				pg.Gamma = priceResult.Gamma * qty
				pg.Vega = priceResult.Vega * qty * sign
				pg.Theta = priceResult.Theta * qty * sign
				pg.Rho = priceResult.Rho * qty * sign
				pg.ModelUsed = priceResult.ModelUsed
			}
		} else {
			// Spot/perp: delta = quantity, other Greeks = 0.
			pg.Delta = pos.NetQty
			pg.Price = pos.AvgPrice
			pg.ModelUsed = "linear"
		}

		agg.TotalDelta += pg.Delta
		agg.TotalGamma += pg.Gamma
		agg.TotalVega += pg.Vega
		agg.TotalTheta += pg.Theta
		agg.TotalRho += pg.Rho

		posGreeks = append(posGreeks, pg)
	}

	resp := greeksResponseDTO{
		BookID:     bookID,
		Positions:  posGreeks,
		Aggregate:  agg,
		ComputedAt: now.Format(time.RFC3339),
	}

	writeJSON(w, http.StatusOK, resp)
}

type riskPriceResult struct {
	Price    float64 `json:"price"`
	Delta    float64 `json:"delta"`
	Gamma    float64 `json:"gamma"`
	Vega     float64 `json:"vega"`
	Theta    float64 `json:"theta"`
	Rho      float64 `json:"rho"`
	ModelUsed string `json:"model_used"`
}

func (h *RiskGreeksHandler) callRiskPrice(req map[string]any) (*riskPriceResult, error) {
	body, _ := json.Marshal(req)
	url := h.riskEngineURL + "/api/v1/risk/price"

	resp, err := h.httpClient.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("risk engine unreachable: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("risk engine returned %d: %s", resp.StatusCode, string(respBody))
	}

	var result riskPriceResult
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("failed to decode risk engine response: %w", err)
	}
	return &result, nil
}

// GetPnL handles GET /api/v1/risk/pnl/{bookId}.
// Computes basic P&L from trades: unrealized = (current_price - entry_price) * qty.
func (h *RiskGreeksHandler) GetPnL(w http.ResponseWriter, r *http.Request) {
	bookID := chi.URLParam(r, "bookId")

	query := `
		SELECT
			t.instrument_id,
			i.underlying,
			SUM(CASE WHEN UPPER(t.direction) = 'BUY' THEN t.quantity ELSE -t.quantity END) as net_qty,
			CASE WHEN SUM(t.quantity) > 0
				THEN SUM(t.quantity * t.price) / SUM(t.quantity)
				ELSE 0
			END as avg_entry_price
		FROM trades t
		JOIN instruments i ON t.instrument_id = i.instrument_id
		WHERE t.trade_status IN ('live', 'amended')`

	args := []any{}
	argN := 1

	if bookID != "" && bookID != "all" {
		query += fmt.Sprintf(" AND t.book_id = $%d", argN)
		args = append(args, bookID)
		argN++
	}

	query += ` GROUP BY t.instrument_id, i.underlying
		HAVING SUM(CASE WHEN UPPER(t.direction) = 'BUY' THEN t.quantity ELSE -t.quantity END) != 0`

	rows, err := h.pool.Query(r.Context(), query, args...)
	if err != nil {
		h.logger.Error("risk pnl query failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query positions for pnl")
		return
	}
	defer rows.Close()

	var totalPnL, realizedPnL, unrealizedPnL float64
	for rows.Next() {
		var instrID, underlying string
		var netQty, avgEntryPrice float64
		if err := rows.Scan(&instrID, &underlying, &netQty, &avgEntryPrice); err != nil {
			continue
		}
		spot := spotDefaults[underlying]
		if spot == 0 {
			spot = avgEntryPrice
		}
		unrealizedPnL += (spot - avgEntryPrice) * netQty
	}
	totalPnL = realizedPnL + unrealizedPnL

	writeJSON(w, http.StatusOK, map[string]any{
		"book_id":        bookID,
		"realized_pnl":   realizedPnL,
		"unrealized_pnl": unrealizedPnL,
		"total_pnl":      totalPnL,
		"daily_pnl":      unrealizedPnL, // simplified
		"pnl_history":    []any{},
		"computed_at":     time.Now().UTC().Format(time.RFC3339),
	})
}

// ── Risk Slide ──

type slideRequest struct {
	BookID   string  `json:"book_id"`
	StepPct  float64 `json:"step_pct"`
	NumSteps int     `json:"num_steps"`
}

type slideBump struct {
	BumpPct float64 `json:"bump_pct"`
	Delta   float64 `json:"delta"`
	Gamma   float64 `json:"gamma"`
	Vega    float64 `json:"vega"`
	Theta   float64 `json:"theta"`
	PnL     float64 `json:"pnl"`
}

type slideResponse struct {
	BookID     string      `json:"book_id"`
	Bumps      []slideBump `json:"bumps"`
	ComputedAt string      `json:"computed_at"`
}

// RiskSlide handles POST /api/v1/risk/slide.
// For each spot bump percentage, it reprices all option positions and returns
// aggregate delta, gamma, vega, theta, and P&L at each level.
func (h *RiskGreeksHandler) RiskSlide(w http.ResponseWriter, r *http.Request) {
	var req slideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.StepPct <= 0 {
		req.StepPct = 5
	}
	if req.NumSteps <= 0 {
		req.NumSteps = 5
	}
	if req.BookID == "" {
		req.BookID = "all"
	}

	positions, err := h.loadPositions(r.Context(), req.BookID)
	if err != nil {
		h.logger.Error("risk slide load positions failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to load positions")
		return
	}

	now := time.Now().UTC()

	// Generate bump percentages: -numSteps*step, ..., 0, ..., +numSteps*step
	numBumps := req.NumSteps*2 + 1
	bumpPcts := make([]float64, numBumps)
	for i := 0; i < numBumps; i++ {
		bumpPcts[i] = float64(i-req.NumSteps) * req.StepPct
	}
	centerIdx := req.NumSteps

	// Separate option positions from linear (spot/perp/future).
	type optionPos struct {
		posIdx  int
		sign    float64
		qty     float64
		spot    float64
		tte     float64
		optType string
		strike  float64
	}

	var optPositions []optionPos
	linearDelta := 0.0

	for i, pos := range positions {
		if pos.InstrumentType != "option" || pos.Strike == nil || pos.Expiry == nil {
			linearDelta += pos.NetQty
			continue
		}
		tte := pos.Expiry.Sub(now).Hours() / (24 * 365.25)
		if tte < 0.001 {
			tte = 0.001
		}
		spot := spotDefaults[pos.Underlying]
		if spot == 0 {
			spot = pos.AvgPrice
		}
		optType := "call"
		if pos.OptionType != nil {
			optType = *pos.OptionType
		}
		sign := 1.0
		if pos.NetQty < 0 {
			sign = -1.0
		}
		optPositions = append(optPositions, optionPos{
			posIdx: i, sign: sign, qty: math.Abs(pos.NetQty),
			spot: spot, tte: tte, optType: optType, strike: *pos.Strike,
		})
	}

	// Price matrix: [optIdx][bumpIdx] — each goroutine writes to a unique cell.
	type cellResult struct {
		delta, gamma, vega, theta, price float64
	}
	matrix := make([][]cellResult, len(optPositions))
	for i := range matrix {
		matrix[i] = make([]cellResult, numBumps)
	}

	// Fire pricing calls concurrently with a semaphore to limit parallelism.
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup

	for oi, op := range optPositions {
		for bi, bp := range bumpPcts {
			wg.Add(1)
			sem <- struct{}{}
			go func(optIdx, bumpIdx int, opt optionPos, bumpPct float64) {
				defer wg.Done()
				defer func() { <-sem }()

				bumpedSpot := opt.spot * (1 + bumpPct/100.0)
				if bumpedSpot <= 0 {
					bumpedSpot = 0.01
				}

				priceReq := map[string]any{
					"instrument_type": "option",
					"option_type":     opt.optType,
					"spot":            bumpedSpot,
					"strike":          opt.strike,
					"time_to_expiry":  opt.tte,
					"volatility":      0.80,
					"risk_free_rate":  0.05,
					"notional":        1.0,
					"model_name":      "black_scholes",
				}

				result, err := h.callRiskPrice(priceReq)
				if err != nil {
					h.logger.Error("risk slide price call failed",
						slog.Float64("bump", bumpPct),
						slog.String("error", err.Error()))
					return
				}

				matrix[optIdx][bumpIdx] = cellResult{
					delta: result.Delta,
					gamma: result.Gamma,
					vega:  result.Vega,
					theta: result.Theta,
					price: result.Price,
				}
			}(oi, bi, op, bp)
		}
	}
	wg.Wait()

	// Aggregate into final slide bumps.
	results := make([]slideBump, numBumps)
	for bi, bp := range bumpPcts {
		results[bi].BumpPct = bp
		results[bi].Delta = linearDelta // linear positions contribute delta at all levels

		for oi, op := range optPositions {
			cell := matrix[oi][bi]
			baseCell := matrix[oi][centerIdx]

			results[bi].Delta += cell.delta * op.qty * op.sign
			results[bi].Gamma += cell.gamma * op.qty
			results[bi].Vega += cell.vega * op.qty * op.sign
			results[bi].Theta += cell.theta * op.qty * op.sign
			results[bi].PnL += (cell.price - baseCell.price) * op.qty * op.sign
		}
	}

	writeJSON(w, http.StatusOK, slideResponse{
		BookID:     req.BookID,
		Bumps:      results,
		ComputedAt: now.Format(time.RFC3339),
	})
}
