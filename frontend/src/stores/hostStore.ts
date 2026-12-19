/**
 * @file hostStore.ts
 * @description The host as the Overview shows it: the header line, the newest sample, the last hour of CPU and download for the sparklines, and the storage summary. `applySample` takes each `metrics/host` message, so the tiles move every 10 s without fetching again.
 * Used by: the Overview page.
 */
import { create } from 'zustand';
import { getHostCurrent, getHostHistory, getHostSummary, getStorageSummary, requestErrorMessage, statusOf, type HostSample, type HostSummary, type Point, type StorageSummary } from '@/api';

const HOUR = 3600;

interface HostState {
  summary: HostSummary | null;
  current: HostSample | null;
  cpuHour: Point[];
  netHour: Point[];
  storage: StorageSummary | null;
  error: string | null;
  load: () => Promise<void>;
  applySample: (sample: HostSample) => void;
}

/** Appends a point and keeps the last hour; a repeated time replaces the last point. */
export function appendHour(points: readonly Point[], point: Point): Point[] {
  const kept = points.filter((p) => p[0] > point[0] - HOUR && p[0] !== point[0]);
  return [...kept, point];
}

export const useHostStore = create<HostState>()((set, get) => ({
  summary: null,
  current: null,
  cpuHour: [],
  netHour: [],
  storage: null,
  error: null,

  load: async () => {
    const [summary, current, history, storage] = await Promise.allSettled([getHostSummary(), getHostCurrent(), getHostHistory(['cpu', 'net_rx'], '1h'), getStorageSummary()]);
    const failed = [summary, history].find((r) => r.status === 'rejected');
    set({
      summary: summary.status === 'fulfilled' ? summary.value : get().summary,
      // 503 means the first sample is a second away; realtime brings it.
      current: current.status === 'fulfilled' ? current.value : get().current,
      cpuHour: history.status === 'fulfilled' ? [...(history.value?.series?.cpu ?? [])] : get().cpuHour,
      netHour: history.status === 'fulfilled' ? [...(history.value?.series?.net_rx ?? [])] : get().netHour,
      storage: storage.status === 'fulfilled' ? storage.value : get().storage,
      error: failed && failed.status === 'rejected' && statusOf(failed.reason) !== 503 ? requestErrorMessage(failed.reason, 'Yard could not read the host.') : null,
    });
  },

  applySample: (sample) => {
    const time = Math.round(Date.parse(sample.time) / 1000);
    set((s) => ({
      current: sample,
      cpuHour: Number.isFinite(time) ? appendHour(s.cpuHour, [time, sample.cpu]) : s.cpuHour,
      netHour: Number.isFinite(time) ? appendHour(s.netHour, [time, sample.net.rx]) : s.netHour,
    }));
  },
}));
