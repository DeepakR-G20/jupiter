import { create } from 'zustand';
import type { Trade } from '../types';

interface TradeState {
  trades: Trade[];
  selectedTradeId: string | null;

  setTrades: (trades: Trade[]) => void;
  addTrade: (trade: Trade) => void;
  updateTrade: (trade: Trade) => void;
  removeTrade: (tradeId: string) => void;
  selectTrade: (tradeId: string | null) => void;
}

export const useTradeStore = create<TradeState>((set) => ({
  trades: [],
  selectedTradeId: null,

  setTrades: (trades: Trade[]) => set({ trades }),

  addTrade: (trade: Trade) =>
    set((state) => ({ trades: [trade, ...state.trades] })),

  updateTrade: (trade: Trade) =>
    set((state) => ({
      trades: state.trades.map((t) =>
        t.trade_id === trade.trade_id ? trade : t,
      ),
    })),

  removeTrade: (tradeId: string) =>
    set((state) => ({
      trades: state.trades.filter((t) => t.trade_id !== tradeId),
    })),

  selectTrade: (tradeId: string | null) =>
    set({ selectedTradeId: tradeId }),
}));
