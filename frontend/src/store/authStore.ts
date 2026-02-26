import { create } from 'zustand';
import type { User } from '../types';
import * as authApi from '../api/auth';
import type { LoginRequest } from '../types';

interface AuthState {
  user: User | null;
  accessToken: string | null;
  refreshToken: string | null;
  isAuthenticated: boolean;
  isLoading: boolean;

  login: (req: LoginRequest) => Promise<void>;
  logout: () => void;
  setUser: (user: User) => void;
  hydrate: () => void;
}

export const useAuthStore = create<AuthState>((set) => ({
  user: null,
  accessToken: localStorage.getItem('jupiter_access_token'),
  refreshToken: localStorage.getItem('jupiter_refresh_token'),
  isAuthenticated: !!localStorage.getItem('jupiter_access_token'),
  isLoading: false,

  login: async (req: LoginRequest) => {
    set({ isLoading: true });
    try {
      const response = await authApi.login(req);
      localStorage.setItem('jupiter_access_token', response.access_token);
      localStorage.setItem('jupiter_refresh_token', response.refresh_token);
      set({
        user: response.user,
        accessToken: response.access_token,
        refreshToken: response.refresh_token,
        isAuthenticated: true,
        isLoading: false,
      });
    } catch (error) {
      set({ isLoading: false });
      throw error;
    }
  },

  logout: () => {
    localStorage.removeItem('jupiter_access_token');
    localStorage.removeItem('jupiter_refresh_token');
    set({
      user: null,
      accessToken: null,
      refreshToken: null,
      isAuthenticated: false,
    });
  },

  setUser: (user: User) => {
    set({ user });
  },

  hydrate: () => {
    const token = localStorage.getItem('jupiter_access_token');
    if (token) {
      set({ accessToken: token, isAuthenticated: true });
      // Fetch user profile
      authApi.getMe().then((user) => {
        set({ user });
      }).catch(() => {
        // Token is invalid, clear auth state
        localStorage.removeItem('jupiter_access_token');
        localStorage.removeItem('jupiter_refresh_token');
        set({
          user: null,
          accessToken: null,
          refreshToken: null,
          isAuthenticated: false,
        });
      });
    }
  },
}));
