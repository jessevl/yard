/**
 * @file useMoves.ts
 * @description Loads the moves once and keeps them current from the `moves` topic for as long as the component that shows them is mounted. Returns the moves that are more than a plan.
 * Used by: the Moves page, the Disks page, the Storage pane's count, the wizard's Bring data in step.
 */
import { useEffect } from 'react';
import type { Move } from '@/api';
import { shownMoves, useMovesStore } from '@/stores/movesStore';
import { useTopic } from './useTopic';

export function useMoves(): Move[] | null {
  const moves = useMovesStore((s) => s.moves);
  useEffect(() => {
    void useMovesStore.getState().load();
  }, []);
  useTopic<Move>('moves', (move) => useMovesStore.getState().apply(move));
  return moves === null ? null : shownMoves(moves);
}
