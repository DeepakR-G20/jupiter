export type TradeStatus = 'live' | 'amended' | 'cancelled' | 'expired' | 'matured';
export type Direction = 'buy' | 'sell';

export interface Trade {
  trade_id: string;
  external_trade_id: string;
  book_id: string;
  instrument_id: string;
  instrument_symbol: string;
  trade_status: TradeStatus;
  direction: Direction;
  quantity: number;
  price: number;
  notional: number;
  trade_date: string;
  settlement_date: string | null;
  counterparty: string;
  venue: string;
  commission: number;
  fees: number;
  trader_id: string;
  strategy_tag: string;
  notes: string;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface CreateTradeRequest {
  book_id: string;
  instrument_id: string;
  direction: Direction;
  quantity: number;
  price: number;
  counterparty: string;
  venue: string;
  strategy_tag?: string;
  notes?: string;
}

export interface AmendTradeRequest {
  trade_id: string;
  quantity?: number;
  price?: number;
  counterparty?: string;
  venue?: string;
  strategy_tag?: string;
  notes?: string;
}

export type TradeEventType =
  | 'trade_created'
  | 'trade_amended'
  | 'trade_cancelled'
  | 'trade_expired'
  | 'trade_matured';

export interface TradeEvent {
  event_id: string;
  trade_id: string;
  event_type: TradeEventType;
  version: number;
  payload: Record<string, unknown>;
  created_at: string;
}
