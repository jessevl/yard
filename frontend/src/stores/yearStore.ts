/**
 * @file yearStore.ts
 * @description The box's year: the counts for one calendar year, read once when the year card is shown. A failed read leaves the card out rather than showing numbers that are not there.
 * Used by: the year card on Overview.
 */
import { create } from 'zustand';
import { getYear, requestErrorMessage, type BoxYear } from '@/api';

interface YearState {
  year: BoxYear | null;
  loading: boolean;
  error: string | null;
  load: (year?: number) => Promise<void>;
}

export const useYearStore = create<YearState>()((set) => ({
  year: null,
  loading: false,
  error: null,

  load: async (year) => {
    set({ loading: true });
    try {
      set({ year: await getYear(year), loading: false, error: null });
    } catch (error) {
      set({ loading: false, error: requestErrorMessage(error, 'Yard could not count the year.') });
    }
  },
}));
