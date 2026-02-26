import apiClient from './client';
import type { Break, ReconRun, ReconStatus } from '../types/recon';

export async function runRecon(exchange: string): Promise<ReconRun> {
  const { data } = await apiClient.post<ReconRun>('/v1/recon/run', {
    exchange,
  });
  return data;
}

export async function getBreaks(
  status?: string,
  exchange?: string,
): Promise<Break[]> {
  const params: Record<string, string> = {};
  if (status) params.status = status;
  if (exchange) params.exchange = exchange;
  const { data } = await apiClient.get<{ breaks: Break[] }>(
    '/v1/recon/breaks',
    { params },
  );
  return data.breaks;
}

export async function getBreak(breakId: string): Promise<Break> {
  const { data } = await apiClient.get<Break>(`/v1/recon/breaks/${breakId}`);
  return data;
}

export async function resolveBreak(
  breakId: string,
  resolution: string,
  resolvedBy: string,
): Promise<Break> {
  const { data } = await apiClient.post<Break>(
    `/v1/recon/breaks/${breakId}/resolve`,
    { resolution, resolved_by: resolvedBy },
  );
  return data;
}

export async function getReconStatus(): Promise<ReconStatus> {
  const { data } = await apiClient.get<ReconStatus>('/v1/recon/status');
  return data;
}
