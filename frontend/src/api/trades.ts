import apiClient from './client';
import type {
  Trade,
  CreateTradeRequest,
  AmendTradeRequest,
  TradeEvent,
} from '../types';

export async function getTrades(params?: {
  book_id?: string;
  status?: string;
  limit?: number;
  offset?: number;
}): Promise<Trade[]> {
  const { data } = await apiClient.get<{ trades: Trade[] }>('/trades', { params });
  return data.trades ?? [];
}

export async function getTrade(tradeId: string): Promise<Trade> {
  const { data } = await apiClient.get<Trade>(`/trades/${tradeId}`);
  return data;
}

export async function createTrade(req: CreateTradeRequest): Promise<Trade> {
  const { data } = await apiClient.post<Trade>('/trades', req);
  return data;
}

export async function amendTrade(req: AmendTradeRequest): Promise<Trade> {
  const { trade_id, ...body } = req;
  const { data } = await apiClient.put<Trade>(`/trades/${trade_id}`, body);
  return data;
}

export async function cancelTrade(tradeId: string): Promise<Trade> {
  const { data } = await apiClient.post<Trade>(`/trades/${tradeId}/cancel`);
  return data;
}

export async function getTradeEvents(tradeId: string): Promise<TradeEvent[]> {
  const { data } = await apiClient.get<{ events: TradeEvent[] }>(
    `/trades/${tradeId}/events`,
  );
  return data.events ?? [];
}
