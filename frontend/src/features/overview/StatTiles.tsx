/**
 * @file StatTiles.tsx
 * @description The four stat tiles of Overview: CPU with temperature, the last hour and load; memory split into apps, system and cache; storage used and free with the estimate until full; network on the primary interface with its speed, ↓/↑ and the last hour of download. On a wide desktop they sit as a 2×2 beside the yard picture. On a phone they are a compact 2×2: a number and a meter each.
 * Used by: OverviewPage.
 */
import type { HostSample, HostSummary, Point, StorageSummary } from '@/api';
import { bytesParts, formatBytes, formatLinkSpeed, formatPercent, formatRate, rateParts } from '@/lib/format';
import { Big, StatTile } from '@/ui/Card';
import { Meter } from '@/ui/Meter';
import { Sparkline } from '@/ui/Sparkline';
import { SegmentBar } from '@frameer/components/ui/SegmentBar';
import { SpaceBar } from '@/ui/space/SpaceBar';
import { SpaceLegend } from '@/ui/space/SpaceLegend';
import { spaceLevel } from '@/ui/space/kinds';
import { useServerTotals } from '@/lib/serverTotals';
import type { CSSProperties } from 'react';

interface TilesProps {
  sample: HostSample | null;
  summary: HostSummary | null;
  storage: StorageSummary | null;
  cpuHour: readonly Point[];
  netHour: readonly Point[];
  compact?: boolean;
  /** Beside the yard picture: a 2×2 on a wide screen, the usual row when the picture is stacked above. */
  beside?: boolean;
}

const memParts = (mem: { apps: number; system: number; cache: number }) => [
  { label: 'Apps', bytes: mem.apps, color: 'var(--coral)' },
  { label: 'System', bytes: mem.system, color: 'var(--hue-gray-stroke)' },
  { label: 'Cache', bytes: mem.cache, color: 'var(--sp-other)' },
];
const pct = (v: number) => formatPercent(v, 0);
const share = (part: number, whole: number) => (whole > 0 ? (part / whole) * 100 : 0);

function estimate(storage: StorageSummary): string {
  if (storage.fullInMonths !== null && storage.fullInMonths >= 2) return `about ${storage.fullInMonths} months at this rate`;
  if (storage.fullInDays !== null) return `about ${storage.fullInDays} ${storage.fullInDays === 1 ? 'day' : 'days'} at this rate`;
  return storage.growthPerDay === null ? 'estimate after a day of readings' : 'not filling up';
}

/** The memory's legend in the space legend's style: a square, the part and its size. */
function MemoryLegend({ parts }: { parts: readonly { label: string; bytes: number; color: string }[] }) {
  return (
    <ul className="sp-legend">
      {parts.map((p) => (
        <li key={p.label} style={{ '--k': p.color } as CSSProperties}>
          <span className="sp-sq" aria-hidden="true" />
          {p.label} <b>{formatBytes(p.bytes)}</b>
        </li>
      ))}
    </ul>
  );
}

export function StatTiles({ sample, summary, storage, cpuHour, netHour, compact = false, beside = false }: TilesProps) {
  // The window ends at the newest reading (render stays pure: no clock read here).
  // The same disks and the same sum as the Storage page's hero (useServerTotals), so the two pages never give different totals.
  const counted = useServerTotals();
  const space = counted && counted.disks > 0 ? { segments: counted.segments, total: counted.total, free: Math.max(0, counted.total - counted.used) } : null;
  const now = sample ? Math.round(Date.parse(sample.time) / 1000) : (cpuHour[cpuHour.length - 1]?.[0] ?? 0);
  const cpu = sample ? Math.round(sample.cpu) : null;
  const mem = sample?.mem;
  const memTotal = mem?.total ?? summary?.memTotal ?? 0;
  const used = mem ? bytesParts(mem.used) : null;
  const total = space ? { size: space.total, used: space.total - space.free, free: space.free } : storage?.total;
  const usedDisk = total ? bytesParts(total.used) : null;
  const down = sample ? rateParts(sample.net.rx) : null;
  const up = sample ? rateParts(sample.net.tx) : null;
  const iface = sample?.net.name || summary?.interface || '';
  const speed = formatLinkSpeed(sample?.net.speed ?? summary?.speed ?? 0);

  if (compact) {
    return (
      <div className="grid grid-cols-2 gap-2.5" data-testid="stat-tiles">
        <StatTile compact kicker="CPU" value={<Big value={cpu === null ? '—' : String(cpu)} unit="%" />}>
          <Meter percent={sample?.cpu ?? 0} label={`CPU ${cpu ?? 0} percent busy`} />
        </StatTile>
        <StatTile compact kicker="Memory" value={<Big value={used?.value ?? '—'} unit={`/ ${formatBytes(memTotal)}`} />}>
          <Meter percent={mem ? share(mem.used, mem.total) : 0} label="Memory used" />
        </StatTile>
        <StatTile compact kicker="Storage" value={<Big value={total ? String(Math.round(share(total.used, total.size))) : '—'} unit="%" />}>
          <Meter percent={total ? share(total.used, total.size) : 0} label="Storage used" />
        </StatTile>
        <StatTile compact kicker="Network" value={<Big prefix="↓" value={down?.value ?? '—'} unit={down?.unit} />} note={up ? `↑ ${up.value} ${up.unit}` : undefined} />
      </div>
    );
  }

  return (
    <div className={`grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(220px,1fr))] ${beside ? 'lg:grid-cols-2' : ''}`} data-testid="stat-tiles">
      <StatTile
        kicker="CPU"
        aside={sample?.temp != null ? `${Math.round(sample.temp)} °C` : undefined}
        value={<Big value={cpu === null ? '—' : String(cpu)} unit="%" />}
        note={sample ? `Load ${sample.load.one.toFixed(2)} · ${sample.load.five.toFixed(2)} · ${sample.load.fifteen.toFixed(2)}` : 'Waiting for the first reading'}
      >
        <Sparkline points={cpuHour} label="CPU over the last hour" format={(v) => formatPercent(v)} step={10} from={now - 3600} to={now} />
      </StatTile>
      <StatTile kicker="Memory" aside={memTotal ? formatBytes(memTotal) : undefined} value={<Big value={used?.value ?? '—'} unit={used ? `${used.unit} used` : undefined} />}>
        {mem ? (
          <>
            <SegmentBar
              label={`Apps ${formatBytes(mem.apps)}, system ${formatBytes(mem.system)}, cache ${formatBytes(mem.cache)} of ${formatBytes(mem.total)}`}
              total={mem.total}
              height={8}
              format={formatBytes}
              segments={memParts(mem).map((p) => ({
                id: p.label,
                label: p.label,
                value: p.bytes,
                color: p.color,
              }))}
            />
            <MemoryLegend parts={memParts(mem)} />
          </>
        ) : null}
      </StatTile>
      <StatTile
        kicker="Storage"
        aside={total ? formatBytes(total.size) : undefined}
        value={<Big value={usedDisk?.value ?? '—'} unit={usedDisk ? `${usedDisk.unit} used` : undefined} />}
        note={storage && total ? `${formatBytes(total.free)} free · ${estimate(storage)}` : undefined}
      >
        {space && space.segments.length > 0 ? (
          <div
            className="flex flex-col gap-2.5"
            data-level={spaceLevel(
              space.segments.reduce((n, x) => n + x.bytes, 0),
              space.total,
            )}
          >
            <SpaceBar segments={space.segments} total={space.total} label="Space used on all disks" />
            <SpaceLegend segments={space.segments} total={space.total} />
          </div>
        ) : (
          <Meter size="lg" percent={total ? share(total.used, total.size) : 0} label={total ? `${pct(share(total.used, total.size))} of storage used` : 'Storage used'} />
        )}
      </StatTile>
      <StatTile
        kicker="Network"
        aside={[iface, speed].filter(Boolean).join(' · ') || undefined}
        value={
          <>
            <Big prefix="↓" value={down?.value ?? '—'} unit={down?.unit} />
            <Big prefix="↑" value={up?.value ?? '—'} unit={up?.unit} />
          </>
        }
        note="Download, last hour"
      >
        <Sparkline points={netHour} label="Download over the last hour" format={formatRate} step={10} from={now - 3600} to={now} tone="ink" />
      </StatTile>
    </div>
  );
}
