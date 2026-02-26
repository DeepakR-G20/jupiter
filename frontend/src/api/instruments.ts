import apiClient from './client';
import type { Instrument } from '../types';

export async function getInstruments(params?: {
  asset_class?: string;
  instrument_type?: string;
  exchange?: string;
  search?: string;
  is_active?: boolean;
}): Promise<Instrument[]> {
  const { data } = await apiClient.get<{ instruments: Instrument[] }>('/instruments', {
    params,
  });
  return data.instruments ?? [];
}

export async function getInstrument(instrumentId: string): Promise<Instrument> {
  const { data } = await apiClient.get<Instrument>(
    `/instruments/${instrumentId}`,
  );
  return data;
}
