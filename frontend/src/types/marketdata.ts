export interface MarketQuote {
  instrument_id: string;
  symbol: string;
  bid: number;
  ask: number;
  mid: number;
  last: number;
  volume_24h: number;
  change_24h: number;
  change_pct_24h: number;
  high_24h: number;
  low_24h: number;
  timestamp: string;
}

export interface OHLCV {
  instrument_id: string;
  open: number;
  high: number;
  low: number;
  close: number;
  volume: number;
  timestamp: string;
}

export interface OrderBook {
  instrument_id: string;
  bids: [number, number][];
  asks: [number, number][];
  timestamp: string;
}
