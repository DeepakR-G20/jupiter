import apiClient from './client';
import type { ChatResponse, ParseResponse } from '../types';

export async function chatPrice(
  input: string,
  sessionId?: string,
  spot?: number,
): Promise<ChatResponse> {
  const { data } = await apiClient.post<ChatResponse>('/chat/price', {
    user_input: input,
    session_id: sessionId,
    spot,
  });
  return data;
}

export async function chatParse(input: string): Promise<ParseResponse> {
  const { data } = await apiClient.post<ParseResponse>('/chat/parse', {
    user_input: input,
  });
  return data;
}
