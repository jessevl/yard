/**
 * @file CompassProcesses.tsx
 * @description Compass's processes and its card: each process (gateway, writing model, search model, pictures, voices) with its memory split into model weights and working memory (context and KV cache, buffers, the runtime) on one scale, its CPU share now, its video memory and restarts; the whole in one line with the container's own count; and with a card, its readings (use, video memory, power against the limit, temperature, clocks, fan, power state, driver).
 * Used by: CompassPage.
 */
import type { CompassInsight, History } from '@/api';
import { LineIcon } from '@/icons/LineIcon';
import { formatBytes, formatPercent, formatUptime } from '@/lib/format';
import { Card, CardHeader } from '@/ui/Card';
import { Meter } from '@/ui/Meter';
import { SegmentBar } from '@frameer/components/ui/SegmentBar';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { componentInfo, formatWatts } from './compassText';

function formatCpu(cpu: number | null): string {
  return cpu === null ? '—' : formatPercent(cpu, cpu < 10 ? 1 : 0);
}

export function CompassProcesses({ insight, history }: { insight: CompassInsight; history: History | null }) {
  // Until Compass has been read twice a process's CPU is unknown; its last sampled point stands in.
  const cpuOf = (c: CompassInsight['components'][number]): number | null => c.cpu ?? history?.series[`cpu.${c.name}`]?.at(-1)?.[1] ?? null;
  const scale = Math.max(...insight.components.map((c) => c.rss), 1);
  const m = insight.memory;
  return (
    <Card label="Processes">
      <CardHeader title="Processes" meta={`${formatBytes(m.rss)} in all: ${formatBytes(m.weights)} model weights, ${formatBytes(m.working)} working`} />
      <ul className="flex flex-col" data-testid="compass-processes">
        {insight.components.map((c) => {
          const info = componentInfo(c.name);
          return (
            <li key={c.name} className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 border-t border-[var(--line)] py-3 first:border-t-0 first:pt-0">
              <span className="grid h-9 w-9 flex-shrink-0 place-items-center rounded-[var(--radius-tab)] bg-[var(--paper-2)] text-[var(--ink-2)]">
                <LineIcon name={info.icon} size={18} />
              </span>
              <span className="min-w-0 flex-[1_1_12rem]">
                <span className="block truncate text-[13.5px] font-[550] text-[var(--ink)]">{info.label}</span>
                <span className="block truncate text-[12.5px] text-[var(--ink-2)]">{c.role}</span>
              </span>
              <span className="flex min-w-0 flex-[2_1_16rem] flex-col gap-1">
                <SegmentBar
                  label={`${info.label}: ${formatBytes(c.weights)} model weights, ${formatBytes(c.working)} working`}
                  total={scale}
                  height={8}
                  format={formatBytes}
                  segments={[
                    { id: 'weights', label: 'Model weights', value: c.weights, color: 'var(--chart-1)' },
                    { id: 'working', label: 'Working', value: c.working, color: 'var(--chart-2)' },
                  ]}
                />
                <span className="text-[12px] tabular-nums text-[var(--ink-2)]">
                  <span className="text-[var(--ink)]">{formatBytes(c.rss)}</span> · {formatBytes(c.weights)} weights · {formatBytes(c.working)} working
                  {c.vram !== null ? ` · ${formatBytes(c.vram)} on the card` : ''}
                </span>
              </span>
              <span className="flex w-[8.5rem] flex-shrink-0 flex-col items-end text-right text-[12.5px] tabular-nums text-[var(--ink-2)]">
                {c.running ? (
                  <>
                    <span className="text-[var(--ink)]">{formatCpu(cpuOf(c))} CPU</span>
                    <span>
                      {formatUptime(c.uptime)}
                      {c.restarts > 0 ? ` · ${c.restarts} ${c.restarts === 1 ? 'restart' : 'restarts'}` : ''}
                    </span>
                  </>
                ) : c.asleep ? (
                  <>
                    <span className="text-[var(--ink)]">Asleep</span>
                    <span>wakes when used</span>
                  </>
                ) : (
                  <StatusWord tone="bad">Not running</StatusWord>
                )}
              </span>
            </li>
          );
        })}
      </ul>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12.5px] text-[var(--ink-2)]">
        <span className="flex items-center gap-1.5">
          <span className="inline-block h-2 w-2 rounded-full bg-[var(--chart-1)]" aria-hidden="true" />
          Model weights: the models' files, held in memory
        </span>
        <span className="flex items-center gap-1.5">
          <span className="inline-block h-2 w-2 rounded-full bg-[var(--chart-2)]" aria-hidden="true" />
          Working: context and its cache, buffers, the runtime
        </span>
        {m.container > 0 ? <span>The container counts {formatBytes(m.container)}, file cache included{m.limit > 0 ? `, of a ${formatBytes(m.limit)} limit` : ''}.</span> : null}
      </div>
    </Card>
  );
}

export function CompassCard({ insight }: { insight: CompassInsight }) {
  const g = insight.gpu.devices[0];
  if (!g) {
    return insight.gpu.error ? (
      <Card label="Graphics card">
        <CardHeader title="Graphics card" />
        <p className="text-[12.5px] text-[var(--ink-2)]">Compass could not read the card: {insight.gpu.error}</p>
      </Card>
    ) : null;
  }
  const vram = g.vram_used !== null && g.vram_total ? (g.vram_used / g.vram_total) * 100 : 0;
  const power = g.power !== null && g.power_limit ? (g.power / g.power_limit) * 100 : 0;
  const facts: [string, string][] = [
    ['Use', g.util === null ? '—' : formatPercent(g.util, 0)],
    ['Memory bus', g.mem_util === null ? '—' : formatPercent(g.mem_util, 0)],
    ['Temperature', g.temp === null ? '—' : `${Math.round(g.temp)} °C`],
    ['Clock', g.sm_clock === null ? '—' : `${Math.round(g.sm_clock)}${g.max_sm_clock ? ` of ${Math.round(g.max_sm_clock)}` : ''} MHz`],
    ['Memory clock', g.mem_clock === null ? '—' : `${Math.round(g.mem_clock)} MHz`],
    ['Fan', g.fan === null ? 'none reported' : formatPercent(g.fan, 0)],
    ['Power state', g.pstate || '—'],
    ['Driver', g.driver || '—'],
  ];
  return (
    <Card label="Graphics card">
      <CardHeader title="Graphics card" meta={g.name} />
      <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(200px,1fr))]">
        <div className="flex flex-col gap-1.5">
          <span className="flex justify-between text-[12.5px] text-[var(--ink-2)]">
            Video memory <span className="tabular-nums text-[var(--ink)]">{g.vram_used !== null && g.vram_total !== null ? `${formatBytes(g.vram_used)} of ${formatBytes(g.vram_total)}` : '—'}</span>
          </span>
          <Meter percent={vram} label={`Video memory ${Math.round(vram)} percent used`} />
        </div>
        <div className="flex flex-col gap-1.5">
          <span className="flex justify-between text-[12.5px] text-[var(--ink-2)]">
            Power <span className="tabular-nums text-[var(--ink)]">{`${formatWatts(g.power)} of ${formatWatts(g.power_limit)}`}</span>
          </span>
          <Meter percent={power} label={`Power ${Math.round(power)} percent of the limit`} />
        </div>
      </div>
      <dl className="grid gap-x-6 gap-y-1.5 text-[12.5px] [grid-template-columns:repeat(auto-fill,minmax(150px,1fr))]">
        {facts.map(([k, v]) => (
          <div key={k} className="flex flex-col">
            <dt className="text-[var(--ink-2)]">{k}</dt>
            <dd className="tabular-nums text-[var(--ink)]">{v}</dd>
          </div>
        ))}
      </dl>
    </Card>
  );
}
