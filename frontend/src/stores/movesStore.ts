/**
 * @file movesStore.ts
 * @description The moves Yard knows (docs/api/moves.md): the list, newest first, kept current by the `moves` topic (each message is one whole move), and the actions on a move: pause, resume ("Copy these again" after a failed check), cancel. Planned moves (a dry run nobody started) are kept out of the list the screens show; the plan sheet reads its own.
 * Used by: the Moves page, the disk cards, the Storage pane's count, the wizard's Bring data in step and the plan sheet, through `lib/useMoves`.
 */
import { create } from 'zustand';
import { cancelMove, listMoves, pauseMove, requestErrorMessage, resumeMove, type Move } from '@/api';

interface MovesState {
  moves: Move[] | null;
  error: string | null;
  /** The last action's failure in the API's words, shown by the panel. */
  actionError: string | null;
  load: () => Promise<void>;
  /** Puts one move, as the topic or an action sent it, in its place; a new one goes first. */
  apply: (move: Move) => void;
  pause: (id: string) => Promise<boolean>;
  resume: (id: string) => Promise<boolean>;
  cancel: (id: string) => Promise<boolean>;
}

function place(list: Move[] | null, move: Move): Move[] {
  const rest = (list ?? []).filter((m) => m.id !== move.id);
  const index = (list ?? []).findIndex((m) => m.id === move.id);
  if (index < 0) return [move, ...rest];
  const next = [...(list ?? [])];
  next[index] = move;
  return next;
}

export const useMovesStore = create<MovesState>()((set, get) => {
  const act = async (what: string, run: () => Promise<Move>): Promise<boolean> => {
    set({ actionError: null });
    try {
      get().apply(await run());
      return true;
    } catch (error) {
      set({ actionError: requestErrorMessage(error, `Yard could not ${what}.`) });
      return false;
    }
  };
  return {
    moves: null,
    error: null,
    actionError: null,

    load: async () => {
      try {
        set({ moves: await listMoves(), error: null });
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not read the moves.') });
      }
    },

    apply: (move) => {
      if (!move?.id) return;
      set((s) => ({ moves: place(s.moves, move) }));
    },

    pause: (id) => act('pause the move', () => pauseMove(id)),
    resume: (id) => act('continue the move', () => resumeMove(id)),
    cancel: (id) => act('cancel the move', () => cancelMove(id)),
  };
});

/** Moves that are not a bare plan: what the screens list. */
export function shownMoves(moves: readonly Move[] | null): Move[] {
  return (moves ?? []).filter((m) => m.state !== 'planned');
}
