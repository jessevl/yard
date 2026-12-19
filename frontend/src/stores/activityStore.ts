/**
 * @file activityStore.ts
 * @description The activity feed, newest first: the first page, more pages on request, and each `activity` realtime message, which is a new entry or a repeat merged into an existing one (same id, replaced in place).
 * Used by: the Overview's Activity card and the Activity page.
 */
import { create } from 'zustand';
import { listActivity, requestErrorMessage, type ActivityEntry } from '@/api';

interface ActivityState {
  items: ActivityEntry[];
  next: string;
  loaded: boolean;
  loadingMore: boolean;
  error: string | null;
  load: (limit?: number) => Promise<void>;
  loadMore: () => Promise<void>;
  applyEntry: (entry: ActivityEntry) => void;
}

/** Puts an entry in its place: replaced when known, otherwise inserted by `created`, newest first. */
export function placeEntry(items: readonly ActivityEntry[], entry: ActivityEntry): ActivityEntry[] {
  const rest = items.filter((item) => item.id !== entry.id);
  return [...rest, entry].sort((a, b) => b.created.localeCompare(a.created));
}

export const useActivityStore = create<ActivityState>()((set, get) => ({
  items: [],
  next: '',
  loaded: false,
  loadingMore: false,
  error: null,

  load: async (limit = 50) => {
    try {
      const page = await listActivity(limit);
      set({ items: page.items, next: page.next, loaded: true, error: null });
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read the activity log.') });
    }
  },

  loadMore: async () => {
    const { next, loadingMore } = get();
    if (!next || loadingMore) return;
    set({ loadingMore: true });
    try {
      const page = await listActivity(50, next);
      set((s) => ({ items: page.items.reduce(placeEntry, s.items), next: page.next, loadingMore: false }));
    } catch (error) {
      set({ loadingMore: false, error: requestErrorMessage(error, 'Yard could not read more of the activity log.') });
    }
  },

  applyEntry: (entry) => {
    if (!entry?.id) return;
    set((s) => ({ items: placeEntry(s.items, entry) }));
  },
}));
