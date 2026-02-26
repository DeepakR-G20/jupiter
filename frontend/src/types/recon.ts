export interface Break {
  break_id: string;
  run_id: string;
  exchange: string;
  instrument_symbol: string;
  break_type: string;
  internal_quantity: number;
  external_quantity: number;
  quantity_diff: number;
  internal_price: number;
  external_price: number;
  status: string;
  resolution: string;
  resolved_by: string;
  detected_at: string;
  resolved_at: string | null;
}

export interface ReconRun {
  run_id: string;
  breaks_found: number;
  positions_matched: number;
  completed_at: string;
}

export interface ExchangeReconStatus {
  exchange: string;
  last_recon: string;
  positions_matched: number;
  open_breaks: number;
  status: string;
}

export interface ReconStatus {
  last_run: string;
  open_breaks: number;
  resolved_today: number;
  exchanges: ExchangeReconStatus[];
}
