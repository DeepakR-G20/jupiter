import apiClient from './client';
import type { Position, PositionSummary } from '../types';

export async function getPositions(bookId?: string): Promise<Position[]> {
  const params = bookId ? { book_id: bookId } : undefined;
  const { data } = await apiClient.get<{ positions: Position[] }>('/positions', { params });
  return data.positions ?? [];
}

export async function getPositionsByBook(
  bookId: string,
): Promise<Position[]> {
  const { data } = await apiClient.get<{ positions: Position[] }>(
    `/positions/${bookId}`,
  );
  return data.positions ?? [];
}

export async function getPositionSummary(
  bookId?: string,
): Promise<PositionSummary> {
  const params = bookId ? { book_id: bookId } : undefined;
  const { data } = await apiClient.get<PositionSummary>(
    '/positions/summary',
    { params },
  );
  return data;
}
