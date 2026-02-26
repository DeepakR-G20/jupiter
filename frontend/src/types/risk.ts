// ── Existing Risk Types ──

export interface RiskMetrics {
  book_id: string;
  var_95: number;
  var_99: number;
  expected_shortfall: number;
  max_drawdown: number;
  sharpe_ratio: number;
  beta: number;
  delta: number;
  gamma: number;
  vega: number;
  theta: number;
  updated_at: string;
}

export interface RiskLimit {
  limit_id: string;
  book_id: string;
  limit_type: 'var' | 'notional' | 'position_count' | 'concentration';
  limit_value: number;
  current_value: number;
  utilization_pct: number;
  is_breached: boolean;
  updated_at: string;
}

// ── Greeks Types ──

export interface PositionGreeks {
  instrument_id: string;
  symbol: string;
  quantity: number;
  delta: number;
  gamma: number;
  vega: number;
  theta: number;
  rho: number;
  price: number;
  model_used?: string;
}

export interface AggregateGreeks {
  total_delta: number;
  total_gamma: number;
  total_vega: number;
  total_theta: number;
  total_rho: number;
  total_pnl: number;
}

export interface GreeksResponse {
  book_id: string;
  positions: PositionGreeks[];
  aggregate: AggregateGreeks;
  computed_at: string;
}

// ── P&L Types ──

export interface PnLEntry {
  book_id: string;
  realized_pnl: number;
  unrealized_pnl: number;
  total_pnl: number;
  timestamp: string;
}

export interface PnLResponse {
  book_id: string;
  realized_pnl: number;
  unrealized_pnl: number;
  total_pnl: number;
  daily_pnl: number;
  pnl_history: PnLEntry[];
  computed_at: string;
}

// ── Pricing Types ──

export interface PriceRequest {
  instrument_type: string;
  option_type?: string;
  spot: number;
  strike: number;
  time_to_expiry: number;
  risk_free_rate?: number;
  dividend_yield?: number;
  volatility: number;
  notional?: number;
  model_name?: string;
}

export interface PriceResponse {
  price: number;
  delta?: number;
  gamma?: number;
  vega?: number;
  theta?: number;
  rho?: number;
  model_used: string;
}

export interface ModelInfo {
  name: string;
  display_name: string;
  description: string;
  supported_instruments: string[];
}

// ── Stress Test Types ──

export interface StressTestRequest {
  book_id: string;
  spot_shocks: number[];
  vol_shocks: number[];
}

export interface StressTestCell {
  spot_shock: number;
  vol_shock: number;
  pnl: number;
}

export interface StressTestResponse {
  book_id: string;
  results: StressTestCell[];
  spot_shocks: number[];
  vol_shocks: number[];
  computed_at: string;
}

// ── Risk Slide Types ──

export interface RiskSlideRequest {
  book_id: string;
  step_pct: number;
  num_steps: number;
}

export interface RiskSlideBump {
  bump_pct: number;
  delta: number;
  gamma: number;
  vega: number;
  theta: number;
  pnl: number;
}

export interface RiskSlideResponse {
  book_id: string;
  bumps: RiskSlideBump[];
  computed_at: string;
}

// ── Chat Pricing Types ──

export interface ParsedTrade {
  instrument_type: string;
  underlying: string;
  direction: string;
  quantity: number;
  strike?: number;
  expiry?: string;
  option_type?: string;
  exchange?: string;
}

export interface PricingResult {
  price: number;
  delta?: number;
  gamma?: number;
  vega?: number;
  theta?: number;
  rho?: number;
  model_used: string;
  spot_ref?: number;
  implied_vol?: number;
}

export interface ChatResponse {
  success: boolean;
  display_message: string;
  parsed_trade?: ParsedTrade;
  pricing_result?: PricingResult;
  error_message?: string;
}

export interface ParseResponse {
  success: boolean;
  parsed_trade?: ParsedTrade;
  raw_interpretation: string;
  error_message?: string;
}

export interface ChatMessage {
  id: string;
  role: 'user' | 'assistant';
  content: string;
  parsed_trade?: ParsedTrade;
  pricing_result?: PricingResult;
  timestamp: Date;
}
