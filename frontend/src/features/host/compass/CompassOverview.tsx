/**
 * @file CompassOverview.tsx
 * @description Host › Compass at a glance and over time: four tiles (CPU now and over the range, memory with its weights and working split, the graphics card's use and power or that Compass runs on the processor, requests per minute with p95 latency and the queue), then charts over the chosen range: CPU and memory per process, requests and errors, latency (p50, p95, first output), writing speed, the queue, and with a card its use, video memory, power against the limit and temperature.
 * Used by: CompassPage.
 */
import type { CompassInsight, History, Point } from '@/api';
import { bytesParts, formatBytes, formatPercent } from '@/lib/format';
import { Big, Card, CardHeader, StatTile } from '@/ui/Card';
import { LineChart } from '@/ui/LineChart';
import { Sparkline } from '@/ui/Sparkline';
import { componentInfo, formatMs, formatPerMin, formatWatts } from './compassText';

const PROCESSES = ['gateway', 'chat', 'embed', 'worker'] as const;

function last(points: readonly Point[]): number | null {
  return points.length ? (points[points.length - 1]?.[1] ?? null) : null;
}

function ChartCard({ title, meta, testId, ...chart }: { title: string; meta?: string; testId?: string } & Omit<Parameters<typeof LineChart>[0], 'title'>) {
  return (
    <Card label={title}>
      <div data-testid={testId} className="contents">
        <CardHeader title={title} meta={meta} />
        <LineChart title={title} {...chart} />
      </div>
    </Card>
  );
}

interface Props {
  insight: CompassInsight;
  history: History | null;
  compact: boolean;
  /** The server has a graphics card, whether Compass uses it or not. */
  card?: boolean;
}

export function CompassTiles({ insight, history, compact, card = false }: Props) {
  const get = (name: string): Point[] => history?.series[name] ?? [];
  const span = { step: history?.step ?? 10, from: history?.from, to: history?.to };
  const gpu = insight.gpu.devices[0];
  const mem = bytesParts(insight.memory.rss);
  const busiest = [...insight.components].filter((c) => c.cpu !== null).sort((a, b) => (b.cpu ?? 0) - (a.cpu ?? 0))[0];
  const waiting = insight.queues.reduce((n, q) => n + q.now + q.later, 0);
  const running = insight.queues.reduce((n, q) => n + q.busy, 0);
  const perMin = last(get('req'));
  // Until Compass has been read twice the live CPU is unknown; the last sampled point stands in.
  const cpu = insight.cpu ?? get('cpu').at(-1)?.[1] ?? null;
  return (
    <div className={compact ? 'grid grid-cols-2 gap-2.5' : 'grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(220px,1fr))]'} data-testid="compass-tiles">
      <StatTile
        compact={compact}
        kicker="CPU"
        aside={compact ? undefined : `${insight.cpus ?? '—'} threads`}
        value={cpu === null ? <Big value="—" /> : <Big value={cpu < 10 ? cpu.toFixed(1) : String(Math.round(cpu))} unit="%" />}
        note={compact ? undefined : busiest && busiest.cpu !== null ? `Most: ${componentInfo(busiest.name).label} ${formatPercent(busiest.cpu, 0)}` : 'Of the whole machine'}
      >
        {compact ? null : <Sparkline points={get('cpu')} label="Compass's CPU over the range" format={(v) => formatPercent(v)} {...span} tone="chart" />}
      </StatTile>
      <StatTile
        compact={compact}
        kicker="Memory"
        aside={compact || !insight.memory.limit ? undefined : `limit ${formatBytes(insight.memory.limit)}`}
        value={<Big value={mem.value} unit={mem.unit} />}
        note={compact ? undefined : `${formatBytes(insight.memory.weights)} model weights · ${formatBytes(insight.memory.working)} working`}
      >
        {compact ? null : <Sparkline points={get('mem')} label="Compass's memory over the range" format={formatBytes} {...span} tone="chart" />}
      </StatTile>
      {gpu ? (
        <StatTile
          compact={compact}
          kicker="Graphics card"
          aside={compact ? undefined : `${formatWatts(gpu.power)} of ${formatWatts(gpu.power_limit)}`}
          value={<Big value={gpu.util === null ? '—' : String(Math.round(gpu.util))} unit="%" />}
          note={
            compact
              ? formatWatts(gpu.power)
              : `${gpu.vram_used !== null && gpu.vram_total !== null ? `${formatBytes(gpu.vram_used)} of ${formatBytes(gpu.vram_total)}` : ''}${gpu.temp !== null ? ` · ${Math.round(gpu.temp)} °C` : ''}`
          }
        >
          {compact ? null : <Sparkline points={get('gpu_util')} label="Graphics card use over the range" format={(v) => formatPercent(v, 0)} {...span} tone="chart" />}
        </StatTile>
      ) : (
        <StatTile compact={compact} kicker="Graphics card" value={<Big value={card ? 'Not used' : 'None'} />} note={compact ? undefined : 'Compass runs on the processor'} testId="compass-no-gpu" />
      )}
      <StatTile
        compact={compact}
        kicker="Requests"
        aside={compact || insight.totals.p95 === null ? undefined : `p95 ${formatMs(insight.totals.p95)}`}
        value={<Big value={perMin === null ? '—' : perMin < 10 ? perMin.toFixed(1) : String(Math.round(perMin))} unit="/min" />}
        note={compact ? undefined : `${running} running · ${waiting} waiting`}
      >
        {compact ? null : <Sparkline points={get('req')} label="Requests per minute over the range" format={formatPerMin} {...span} tone="chart" />}
      </StatTile>
    </div>
  );
}

export function CompassCharts({ insight, history }: Omit<Props, 'compact' | 'card'>) {
  const get = (name: string): Point[] => history?.series[name] ?? [];
  const span = { step: history?.step ?? 10, from: history?.from ?? 0, to: history?.to ?? 1, dayLabels: history ? history.range !== '1h' && history.range !== '24h' : false };
  const perProcess = (prefix: string) => PROCESSES.map((p) => ({ name: componentInfo(p).label, points: get(`${prefix}.${p}`) }));
  const hasGpu = insight.gpu.present || get('gpu_util').length > 0;
  const vramTotal = last(get('gpu_vram_total')) ?? insight.gpu.devices[0]?.vram_total ?? undefined;
  return (
    <div className="grid items-start gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,420px),1fr))]" data-testid="compass-charts">
      <ChartCard title="CPU by process" meta="Share of the whole machine" series={perProcess('cpu')} format={(v) => formatPercent(v, 0)} min={0} minSpan={5} {...span} />
      <ChartCard title="Memory by process" series={perProcess('mem')} format={formatBytes} min={0} {...span} />
      <ChartCard
        title="Requests"
        meta="Per minute"
        series={[
          { name: 'Requests', points: get('req') },
          { name: 'Errors', points: get('err') },
          { name: 'Busy, turned away', points: get('rejected') },
        ]}
        format={formatPerMin}
        min={0}
        minSpan={1}
        {...span}
      />
      <ChartCard
        title="Latency"
        meta="Whole request, and the first words of a stream"
        series={[
          { name: 'p50', points: get('lat_p50') },
          { name: 'p95', points: get('lat_p95') },
          { name: 'First output p50', points: get('first_p50') },
        ]}
        format={formatMs}
        min={0}
        minSpan={100}
        {...span}
      />
      <ChartCard
        title="Queue"
        series={[
          { name: 'People waiting', points: get('queue_now') },
          { name: 'Background waiting', points: get('queue_later') },
          { name: 'Slots working', points: get('busy') },
        ]}
        format={(v) => v.toFixed(v < 10 && v % 1 !== 0 ? 1 : 0)}
        min={0}
        minSpan={2}
        {...span}
      />
      <ChartCard title="Writing speed" meta="Tokens written per second" series={[{ name: 'Tokens per second', points: get('tok_out') }]} format={(v) => `${v.toFixed(v < 10 ? 1 : 0)}/s`} min={0} minSpan={1} {...span} />
      {hasGpu ? (
        <>
          <ChartCard testId="compass-gpu-charts" title="Graphics card use" series={[{ name: 'Use', points: get('gpu_util') }]} format={(v) => formatPercent(v, 0)} min={0} max={100} {...span} />
          <ChartCard title="Video memory" series={[{ name: 'Used', points: get('gpu_vram') }]} format={formatBytes} min={0} max={vramTotal ?? undefined} {...span} />
          <ChartCard
            title="Power"
            series={[
              { name: 'Drawn', points: get('gpu_power') },
              { name: 'Limit', points: get('gpu_power_limit') },
            ]}
            format={formatWatts}
            min={0}
            {...span}
          />
          <ChartCard title="Card temperature" series={[{ name: 'Temperature', points: get('gpu_temp') }]} format={(v) => `${Math.round(v)} °C`} minSpan={10} {...span} />
        </>
      ) : null}
    </div>
  );
}
