/**
 * @file resourcesStore.ts
 * @description The Resources page's data: the host's history over the chosen range for every per-device series the newest sample names (cores, disks, interfaces), and that sample for the sensor list. In the 1 h range each `metrics/host` message is appended, so the charts move while the page is open.
 * Used by: the Resources page.
 */
import { create } from 'zustand';
import { getHostCurrent, getHostHistory, requestErrorMessage, type History, type HostSample, type MetricsRange, type Point } from '@/api';

/** The server takes at most 40 series per request. */
const MAX_SERIES = 40;

/** The series the page draws, named after what this host has. */
export function seriesFor(sample: HostSample | null): string[] {
  const names = ['cpu', 'temp', 'mem_used', 'mem_apps', 'mem_system', 'mem_cache'];
  if (sample?.graphics) names.push('gpu_use', 'gpu_power', 'gpu_temp');
  if (sample) {
    sample.cores.forEach((_, index) => names.push(`core.${index}`));
    sample.disks.forEach((disk) => names.push(`disk_read.${disk.name}`, `disk_write.${disk.name}`));
    sample.interfaces.forEach((net) => names.push(`net_rx.${net.name}`, `net_tx.${net.name}`));
  }
  return names.slice(0, MAX_SERIES);
}

/** A live sample as one value per series name, as history stores them. */
export function sampleValues(sample: HostSample): Record<string, number> {
  const values: Record<string, number> = { cpu: sample.cpu, mem_used: sample.mem.used, mem_apps: sample.mem.apps, mem_system: sample.mem.system, mem_cache: sample.mem.cache };
  if (sample.temp !== null) values.temp = sample.temp;
  const card = sample.graphics;
  if (card && card.use !== null) values.gpu_use = card.use;
  if (card && card.power !== null) values.gpu_power = card.power;
  if (card && card.temp !== null) values.gpu_temp = card.temp;
  sample.cores.forEach((value, index) => (values[`core.${index}`] = value));
  sample.disks.forEach((disk) => {
    values[`disk_read.${disk.name}`] = disk.read;
    values[`disk_write.${disk.name}`] = disk.write;
  });
  sample.interfaces.forEach((net) => {
    values[`net_rx.${net.name}`] = net.rx;
    values[`net_tx.${net.name}`] = net.tx;
  });
  return values;
}

interface ResourcesState {
  range: MetricsRange;
  history: History | null;
  current: HostSample | null;
  loading: boolean;
  error: string | null;
  load: (range: MetricsRange) => Promise<void>;
  applySample: (sample: HostSample) => void;
}

export const useResourcesStore = create<ResourcesState>()((set, get) => ({
  range: '1h',
  history: null,
  current: null,
  loading: false,
  error: null,

  load: async (range) => {
    set({ range, loading: true });
    try {
      const current = get().current ?? (await getHostCurrent().catch(() => null));
      const history = await getHostHistory(seriesFor(current), range);
      // A slower answer for a range the person already left is dropped.
      if (get().range === range) set({ history, current, loading: false, error: null });
    } catch (error) {
      set({ loading: false, error: requestErrorMessage(error, 'Yard could not read the metrics history.') });
    }
  },

  applySample: (sample) => {
    const { history, range } = get();
    if (!history || range !== '1h') {
      set({ current: sample });
      return;
    }
    const time = Math.round(Date.parse(sample.time) / 1000);
    const values = sampleValues(sample);
    const series: Record<string, Point[]> = {};
    for (const [name, points] of Object.entries(history.series)) {
      const value = values[name];
      const kept = points.filter((p) => p[0] > time - 3600 && p[0] < time);
      series[name] = value === undefined ? kept : [...kept, [time, value]];
    }
    set({ current: sample, history: { ...history, from: time - 3600, to: time, series } });
  },
}));
