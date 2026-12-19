/**
 * @file auditStore.ts
 * @description The audit log, newest first, a page at a time: who, what, when and from where, for every change Yard makes.
 * Used by: the Audit log screen.
 */
import { create } from 'zustand';
import { listAudit, requestErrorMessage, type AuditEntry, type AuditFilter } from '@/api';

interface AuditState {
  items: AuditEntry[];
  next: string | null;
  loaded: boolean;
  loadingMore: boolean;
  error: string | null;
  filter: AuditFilter;
  /** Changes the filter and reads the first page again. */
  setFilter: (filter: AuditFilter) => Promise<void>;
  load: () => Promise<void>;
  loadMore: () => Promise<void>;
}

export const useAuditStore = create<AuditState>()((set, get) => ({
  items: [],
  next: null,
  loaded: false,
  loadingMore: false,
  error: null,
  filter: {},

  setFilter: async (filter) => {
    set({ filter });
    await get().load();
  },

  load: async () => {
    try {
      const page = await listAudit({ limit: 50, ...get().filter });
      set({ items: page.items, next: page.next, loaded: true, error: null });
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read the audit log.') });
    }
  },
  loadMore: async () => {
    const { next, loadingMore } = get();
    if (!next || loadingMore) return;
    set({ loadingMore: true });
    try {
      const page = await listAudit({ limit: 50, before: next, ...get().filter });
      set((s) => ({ items: [...s.items, ...page.items], next: page.next, loadingMore: false }));
    } catch (error) {
      set({ loadingMore: false, error: requestErrorMessage(error, 'Yard could not read more of the audit log.') });
    }
  },
}));
