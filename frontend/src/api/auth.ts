import apiClient from './client';
import type { LoginRequest, LoginResponse, User } from '../types';

export async function login(req: LoginRequest): Promise<LoginResponse> {
  const { data } = await apiClient.post<LoginResponse>('/auth/login', req);
  return data;
}

export async function refreshToken(token: string): Promise<LoginResponse> {
  const { data } = await apiClient.post<LoginResponse>('/auth/refresh', {
    refresh_token: token,
  });
  return data;
}

export async function getMe(): Promise<User> {
  const { data } = await apiClient.get<User>('/auth/me');
  return data;
}

export async function logout(): Promise<void> {
  await apiClient.post('/auth/logout');
}
