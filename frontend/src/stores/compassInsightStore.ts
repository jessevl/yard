/**
 * @file compassInsightStore.ts
 * @description Host › Compass's insight: the live read (processes, card, per-function and per-app lines over the chosen window, models, disk, update) every 10 s while the page is open, and the sampled history over the chosen range: the charts' series, and each function's requests per minute for the table's trend line.
 * Used by: the Compass page.
 */
import { create } from 'zustand';
import { getCompassHistory, getCompassInsight, requestErrorMessage, type CompassInsight, type CompassWindow, type History, type MetricsRange } from '@/api';

/** The charts' series (the server takes at most 40 per request). */
export const CHART_SERIES = [
  'cpu', 'cpu.gateway', 'cpu.chat', 'cpu.embed', 'cpu.worker',
  'mem', 'mem.gateway', 'mem.chat', 'mem.embed', 'mem.worker',
  'gpu_util', 'gpu_vram', 'gpu_vram_total', 'gpu_power', 'gpu_power_limit', 'gpu_temp',
  'req', 'err', 'rejected', 'tok_out', 'queue_now', 'queue_later', 'busy', 'lat_p50', 'lat_p95', 'first_p50',
] as const;

/** A function's series suffix: metrics series allow no slash. */
export function seriesKey(fn: string): string {
  return fn.replace('/', ':');
}

interface CompassInsightState {
  range: MetricsRange;
  window: CompassWindow;
  insight: CompassInsight | null;
  history: History | null;
  /** Requests per minute per function, for the table's trend lines. */
  trends: History | null;
  error: string | null;
  loadInsight: () => Promise<void>;
  loadHistory: () => Promise<void>;
  setRange: (range: MetricsRange) => Promise<void>;
  setWindow: (window: CompassWindow) => Promise<void>;
}

export const useCompassInsightStore = create<CompassInsightState>()((set, get) => ({
  range: '24h',
  window: '24h',
  insight: null,
  history: null,
  trends: null,
  error: null,

  loadInsight: async () => {
    try {
      const insight = await getCompassInsight(get().window);
      const known = new Set(get().insight?.functions.map((f) => f.name));
      const grew = insight.functions.some((f) => !known.has(f.name));
      set({ insight, error: null });
      if (grew && insight.functions.length > 0) void loadTrends(get, set);
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read what Compass is doing.') });
    }
  },

  loadHistory: async () => {
    try {
      const history = await getCompassHistory(CHART_SERIES, get().range);
      set({ history });
      await loadTrends(get, set);
    } catch (error) {
      set({ error: requestErrorMessage(error, "Yard could not read Compass's history.") });
    }
  },

  setRange: async (range) => {
    set({ range });
    await get().loadHistory();
  },

  setWindow: async (window) => {
    set({ window });
    await get().loadInsight();
  },
}));

async function loadTrends(get: () => CompassInsightState, set: (s: Partial<CompassInsightState>) => void) {
  const fns = get().insight?.functions.map((f) => `req.${seriesKey(f.name)}`).slice(0, 40) ?? [];
  if (fns.length === 0) return;
  try {
    set({ trends: await getCompassHistory(fns, get().range) });
  } catch {
    // The table shows no trend line; the numbers stay.
  }
}
