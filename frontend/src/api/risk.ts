import apiClient from './client';
import type {
  GreeksResponse,
  PnLResponse,
  PriceRequest,
  PriceResponse,
  ModelInfo,
  StressTestRequest,
  StressTestResponse,
  RiskSlideRequest,
  RiskSlideResponse,
} from '../types';

export async function getRiskGreeks(bookId: string): Promise<GreeksResponse> {
  const { data } = await apiClient.get<GreeksResponse>(
    `/risk/greeks/${bookId}`,
  );
  return data;
}

export async function getRiskPnL(bookId: string): Promise<PnLResponse> {
  const { data } = await apiClient.get<PnLResponse>(
    `/risk/pnl/${bookId}`,
  );
  return data;
}

export async function priceInstrument(
  params: PriceRequest,
): Promise<PriceResponse> {
  const { data } = await apiClient.post<PriceResponse>(
    '/risk/price',
    params,
  );
  return data;
}

export async function listModels(): Promise<ModelInfo[]> {
  const { data } = await apiClient.get<ModelInfo[]>('/risk/models');
  return data;
}

export async function runStressTest(
  params: StressTestRequest,
): Promise<StressTestResponse> {
  const { data } = await apiClient.post<StressTestResponse>(
    '/risk/stress',
    params,
  );
  return data;
}

export async function getRiskSlide(
  params: RiskSlideRequest,
): Promise<RiskSlideResponse> {
  const { data } = await apiClient.post<RiskSlideResponse>(
    '/risk/slide',
    params,
  );
  return data;
}
