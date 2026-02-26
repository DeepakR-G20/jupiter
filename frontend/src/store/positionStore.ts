import { create } from 'zustand';
import type { Position } from '../types';

interface PositionState {
  positions: Position[];
  selectedPositionId: string | null;

  setPositions: (positions: Position[]) => void;
  updatePosition: (position: Position) => void;
  removePosition: (positionId: string) => void;
  selectPosition: (positionId: string | null) => void;
}

export const usePositionStore = create<PositionState>((set) => ({
  positions: [],
  selectedPositionId: null,

  setPositions: (positions: Position[]) => set({ positions }),

  updatePosition: (position: Position) =>
    set((state) => {
      const idx = state.positions.findIndex(
        (p) => p.position_id === position.position_id,
      );
      if (idx >= 0) {
        const updated = [...state.positions];
        updated[idx] = position;
        return { positions: updated };
      }
      // New position -- prepend
      return { positions: [position, ...state.positions] };
    }),

  removePosition: (positionId: string) =>
    set((state) => ({
      positions: state.positions.filter((p) => p.position_id !== positionId),
    })),

  selectPosition: (positionId: string | null) =>
    set({ selectedPositionId: positionId }),
}));
