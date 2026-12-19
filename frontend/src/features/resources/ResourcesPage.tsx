/**
 * @file ResourcesPage.tsx
 * @description Resources: CPU per core, the CPU temperature, memory (used, apps, system, cache), the NVIDIA card's power and use, disk I/O per disk and network per interface over 1 h, 24 h, 7 d, 30 d or 1 y, and the temperature and fan sensors the hardware reports. History comes from `/metrics/host`; in the 1 h range `metrics/host` keeps it moving.
 * Used by: the /resources route.
 */
import { useEffect } from 'react';
import type { HostSample, MetricsRange, Point } from '@/api';
import { formatBytes, formatLinkSpeed, formatPercent, formatRate, formatThroughput } from '@/lib/format';
import { formatWatts } from '@/features/host/compass/compassText';
import { useTopic } from '@/lib/useTopic';
import { useResourcesStore } from '@/stores/resourcesStore';
import { Card, CardHeader } from '@/ui/Card';
import { Segmented } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { LineChart, type ChartSeries } from '@/ui/LineChart';
import { useSettled } from '@/ui/useSettled';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';

const RANGES: { value: MetricsRange; label: string }[] = [
  { value: '1h', label: '1h' },
  { value: '24h', label: '24h' },
  { value: '7d', label: '7d' },
  { value: '30d', label: '30d' },
  { value: '1y', label: '1y' },
];

const RANGE_WORDS: Record<MetricsRange, string> = { '1h': 'the last hour', '24h': 'the last 24 hours', '7d': 'the last 7 days', '30d': 'the last 30 days', '1y': 'the last year' };

function ChartCard({ title, meta, ...chart }: { title: string; meta?: string } & Omit<Parameters<typeof LineChart>[0], 'title'>) {
  return (
    <Card label={title}>
      <CardHeader title={title} meta={meta} />
      <LineChart title={title} {...chart} />
    </Card>
  );
}

function Sensors({ sample }: { sample: HostSample | null }) {
  const sensors = [...(sample?.temps ?? []).map((s) => ({ ...s, text: `${Math.round(s.value)} °C` })), ...(sample?.fans ?? []).map((s) => ({ ...s, text: `${Math.round(s.value)} rpm` }))];
  return (
    <Card label="Sensors">
      <CardHeader title="Sensors" meta="Now" />
      {sensors.length === 0 ? (
        <EmptyState kind="search" size="compact">
          This hardware reports no temperature or fan sensors.
        </EmptyState>
      ) : (
        <ul className="grid gap-x-6 [grid-template-columns:repeat(auto-fill,minmax(220px,1fr))]">
          {sensors.map((sensor) => (
            <li key={`${sensor.chip}/${sensor.label}`} className="flex items-center gap-3 border-t border-[var(--line)] py-2 text-[13px]">
              <span className="min-w-0 flex-1 truncate">
                {sensor.label} <span className="text-[var(--ink-2)]">· {sensor.chip}</span>
              </span>
              <span className="tabular-nums">{sensor.text}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

export function ResourcesPage() {
  const range = useResourcesStore((s) => s.range);
  const history = useResourcesStore((s) => s.history);
  const current = useResourcesStore((s) => s.current);
  const loading = useResourcesStore((s) => s.loading);
  const error = useResourcesStore((s) => s.error);
  const load = useResourcesStore((s) => s.load);
  useEffect(() => {
    void load(useResourcesStore.getState().range);
  }, [load]);
  useTopic<HostSample>('metrics/host', (sample) => useResourcesStore.getState().applySample(sample));

  const settled = useSettled(Boolean(current && history) || Boolean(error));
  const series = history?.series ?? {};
  const get = (name: string): Point[] => series[name] ?? [];
  const span = { step: history?.step ?? 10, from: history?.from ?? 0, to: history?.to ?? 1, dayLabels: range !== '1h' && range !== '24h' };
  const cores = current?.cores.map((_, index) => ({ name: `Core ${index + 1}`, points: get(`core.${index}`) })) ?? [];
  const cpu: ChartSeries[] = cores.length > 0 ? cores : [{ name: 'CPU', points: get('cpu') }];
  const hasTemp = get('temp').length > 0;
  const card = current?.graphics;

  return (
    <Page testId="resources-page">
      <PageHeader
        title="Resources"
        sub={loading && !history ? 'Reading the history…' : `Averages over ${RANGE_WORDS[range]}${history ? `, one point per ${history.step >= 86400 ? 'day' : history.step >= 3600 ? `${history.step / 3600} h` : history.step >= 60 ? `${history.step / 60} min` : `${history.step} s`}` : ''}`}
        actions={<Segmented label="Time range" options={RANGES} value={range} onChange={(value) => void load(value)} />}
      />
      <ErrorLine message={error} />
      {!settled ? <PageSkeleton rows={[[275, 275], [249, 275], [275, 275], [275, 275], 174]} label="Reading the history…" /> : null}
      {settled ? <div className="grid items-start gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,460px),1fr))]">
        <ChartCard title="CPU per core" meta={current ? `${current.cores.length} ${current.cores.length === 1 ? 'thread' : 'threads'}` : undefined} series={cpu} format={(v) => formatPercent(v, 0)} min={0} max={100} {...span} />
        <ChartCard
          title="Memory"
          series={[
            { name: 'Used', points: get('mem_used') },
            { name: 'Apps', points: get('mem_apps') },
            { name: 'System', points: get('mem_system') },
            { name: 'Cache', points: get('mem_cache') },
          ]}
          format={formatBytes}
          min={0}
          max={current?.mem.total}
          {...span}
        />
        {hasTemp ? <ChartCard title="CPU temperature" series={[{ name: 'Package', points: get('temp') }]} format={(v) => `${Math.round(v)} °C`} {...span} /> : null}
        {card && get('gpu_power').length > 0 ? (
          <ChartCard
            title="Graphics card power"
            meta={card.power === null ? undefined : `${formatWatts(card.power)} now${card.powerLimit === null ? '' : `, at most ${formatWatts(card.powerLimit)}`}`}
            series={[{ name: 'Drawn', points: get('gpu_power') }]}
            format={formatWatts}
            min={0}
            {...span}
          />
        ) : null}
        {card && get('gpu_use').length > 0 ? (
          <ChartCard title="Graphics card use" meta={card.temp === null ? undefined : `${Math.round(card.temp)} °C now`} series={[{ name: 'In use', points: get('gpu_use') }]} format={(v) => formatPercent(v, 0)} min={0} max={100} {...span} />
        ) : null}
        {(current?.disks ?? []).map((disk) => (
          <ChartCard
            key={disk.name}
            title={`Disk ${disk.name}`}
            meta={`${Math.round(disk.busy)}% busy now`}
            series={[
              { name: 'Read', points: get(`disk_read.${disk.name}`) },
              { name: 'Write', points: get(`disk_write.${disk.name}`) },
            ]}
            format={formatThroughput}
            {...span}
          />
        ))}
        {(current?.interfaces ?? []).map((net) => (
          <ChartCard
            key={net.name}
            title={`Network ${net.name}`}
            meta={net.speed ? `${formatLinkSpeed(net.speed)} link` : undefined}
            series={[
              { name: 'Download', points: get(`net_rx.${net.name}`) },
              { name: 'Upload', points: get(`net_tx.${net.name}`) },
            ]}
            format={formatRate}
            {...span}
          />
        ))}
      </div> : null}
      {settled ? <Sensors sample={current} /> : null}
    </Page>
  );
}
