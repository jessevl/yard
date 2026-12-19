/**
 * @file AppHistoryCard.tsx
 * @description App detail's CPU and memory history: two charts over 24 h, 7 d or 30 d, with the axes, the start, middle and end times, and the hover readout of the Resources page (the same LineChart). An app with several containers draws the whole app and one line per container, named in the legend and the readout, so a heavy container shows. Ranges already read are kept, so going back to one is instant; the range changes at once and the chart says it is reading until the answer is in.
 * Used by: AppOverviewTab.
 */
import { useEffect, useState } from 'react';
import { getContainerHistory, getProjectHistory, type App, type History, type MetricsRange, type Point } from '@/api';
import { formatBytes, formatPercent } from '@/lib/format';
import { Card, CardHeader } from '@/ui/Card';
import { Segmented } from '@/ui/controls';
import { LineChart, type ChartSeries } from '@/ui/LineChart';

const RANGES: { value: Extract<MetricsRange, '24h' | '7d' | '30d'>; label: string }[] = [
  { value: '24h', label: '24 h' },
  { value: '7d', label: '7 d' },
  { value: '30d', label: '30 d' },
];

const WORDS: Record<string, string> = { '24h': 'the last 24 hours', '7d': 'the last 7 days', '30d': 'the last 30 days' };

interface Loaded {
  step: number;
  from: number;
  to: number;
  /** The whole app first (when it has several containers), then each container. */
  parts: { name: string; cpu: Point[]; mem: Point[] }[];
}

const SERIES = ['cpu', 'mem'] as const;

async function read(app: App, range: MetricsRange): Promise<Loaded> {
  // A 404 means Yard never sampled it: that part has no points.
  const safe = (request: Promise<History>) => request.catch(() => null);
  const compose = app.kind === 'compose' && Boolean(app.project);
  const several = app.containers.length > 1;
  const whole = compose ? safe(getProjectHistory(app.project ?? '', SERIES, range)) : null;
  const each = several || !compose ? app.containers.map((c) => safe(getContainerHistory(c.id, SERIES, range))) : [];
  const [total, ...parts] = await Promise.all([whole, ...each]);
  const named = app.containers.filter((_, i) => each[i]).map((c) => c.service || c.name);
  const sources: { name: string; history: History | null }[] = [];
  if (total && (several || !each.length)) sources.push({ name: several ? 'Whole app' : app.name, history: total });
  parts.forEach((history, i) => sources.push({ name: named[i] ?? '', history }));
  const first = sources.find((s) => s.history)?.history;
  return {
    step: first?.step ?? 300,
    from: first?.from ?? 0,
    to: first?.to ?? 1,
    parts: sources.map((s) => ({ name: s.name, cpu: [...(s.history?.series.cpu ?? [])], mem: [...(s.history?.series.mem ?? [])] })),
  };
}

export type HistoryRange = '24h' | '7d' | '30d';

/** `range` and `onRange` let the page own the range, so the CPU tile above follows it; `onCpu` hands up the app's CPU line for the chosen range. */
export function AppHistoryCard({ app, range: given, onRange, onCpu }: { app: App; range?: HistoryRange; onRange?: (range: HistoryRange) => void; onCpu?: (points: Point[] | undefined) => void }) {
  const [own, setOwn] = useState<HistoryRange>('24h');
  const range = given ?? own;
  const setRange = (next: HistoryRange) => (onRange ? onRange(next) : setOwn(next));
  const [data, setData] = useState<Record<string, Loaded | undefined>>({});
  const [failedKey, setFailedKey] = useState<string | null>(null);
  // Keyed by app and range, so a read that finishes after the person moved on is not shown under the wrong key.
  const key = `${app.slug}/${range}`;
  const ids = app.containers.map((c) => c.id).join(',');
  const have = Boolean(data[key]);
  useEffect(() => {
    if (have) return;
    let live = true;
    read(app, range)
      .then((loaded) => live && setData((d) => ({ ...d, [key]: loaded })))
      .catch(() => live && setFailedKey(key));
    return () => {
      live = false;
    };
    // The containers' ids, not the app object, decide whether a read is repeated (the app object changes every second with its usage).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, ids, have]);

  const now = data[key];
  const wholeCpu = now?.parts[0]?.cpu;
  useEffect(() => {
    onCpu?.(wholeCpu);
  }, [wholeCpu, onCpu]);
  const failed = failedKey === key && !now;
  const series = (pick: 'cpu' | 'mem'): ChartSeries[] => (now?.parts ?? []).map((p) => ({ name: p.name, points: p[pick] }));
  const span = { step: now?.step ?? 300, from: now?.from ?? 0, to: now?.to ?? 1, dayLabels: range !== '24h' };
  const reading = !now && !failed;
  // The legend (one row, or two for an app with several containers) appears with the data; the grid keeps its height while it is read.
  return (
    <Card label="History">
      <div className="flex flex-wrap items-center gap-2.5">
        <CardHeader title="CPU and memory" meta={reading ? 'Reading…' : failed ? 'Could not read the history' : `Average over ${WORDS[range]}`} />
        <Segmented label="Time range" options={RANGES} value={range} onChange={setRange} />
      </div>
      <div className={`grid items-start gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,420px),1fr))] ${reading ? 'opacity-60' : ''}`} data-testid="app-history" aria-busy={reading} style={{ minHeight: app.containers.length > 1 ? 233 : 185 }}>
        <LineChart title="CPU" series={series('cpu')} format={(v) => formatPercent(v)} min={0} minSpan={2} {...span} />
        <LineChart title="Memory" series={series('mem')} format={formatBytes} min={0} {...span} />
      </div>
    </Card>
  );
}
