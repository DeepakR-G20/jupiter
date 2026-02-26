export interface Position {
  position_id: string;
  book_id: string;
  instrument_id: string;
  instrument_symbol: string;
  net_quantity: number;
  average_price: number;
  realized_pnl: number;
  unrealized_pnl: number;
  total_pnl: number;
  market_value: number;
  cost_basis: number;
  last_trade_date: string;
  updated_at: string;
}

export interface PositionSummary {
  book_id: string;
  total_market_value: number;
  total_realized_pnl: number;
  total_unrealized_pnl: number;
  total_pnl: number;
  position_count: number;
}
