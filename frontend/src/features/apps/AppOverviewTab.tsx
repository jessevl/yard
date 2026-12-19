/**
 * @file AppOverviewTab.tsx
 * @description App detail's Overview tab: CPU over 24 h, memory against its limit, CPU and memory history over 24 h, 7 d or 30 d (per container for apps with several), the app's storage (App data and Files tiles, with Move…), the containers table (state, CPU, memory, ports), the Updates card (for apps Yard manages) and the last lines of the main service's log with a way to the Logs tab.
 * Used by: AppDetailPage.
 */
import { useEffect, useState } from 'react';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { getAppLogs, type App, type Container, type LogLine, type Point } from '@/api';
import { formatBytes, formatPercent } from '@/lib/format';
import { Big, Card, CardHeader, StatTile } from '@/ui/Card';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { Meter } from '@/ui/Meter';
import { Sparkline } from '@/ui/Sparkline';
import { containerStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { ContainerDialog, ContainerMenu } from './ContainerParts';
import { mainContainer } from './appText';
import { OldCopies, StorageTiles } from './storage/StorageTiles';
import { useAppStorage } from './storage/useAppStorage';
import { AppHistoryCard, type HistoryRange } from './AppHistoryCard';
import { UpdatesCard } from './updates/UpdatesCard';

function Ports({ container }: { container: Container }) {
  const published = container.ports.filter((p) => p.public);
  if (published.length === 0) return <span className="text-[12.5px] text-[var(--ink-2)]">internal</span>;
  return (
    <span className="flex flex-wrap gap-1">
      {published.map((p) => (
        <span key={`${p.public}/${p.private}/${p.proto}`} className="inline-flex h-6 items-center rounded-full bg-[var(--paper-3)] px-[9px] font-mono text-[11.5px] text-[var(--ink-2)]">
          {p.public === p.private ? p.public : `${p.public} → ${p.private}`}
          {p.proto === 'udp' ? '/udp' : ''}
        </span>
      ))}
    </span>
  );
}

const RANGE_SPAN: Record<HistoryRange, { seconds: number; kicker: string; words: string; day: boolean }> = {
  '24h': { seconds: 86400, kicker: 'CPU · 24 h', words: '24 hours', day: false },
  '7d': { seconds: 7 * 86400, kicker: 'CPU · 7 d', words: '7 days', day: true },
  '30d': { seconds: 30 * 86400, kicker: 'CPU · 30 d', words: '30 days', day: true },
};

function CpuTile({ app, points, range }: { app: App; points: Point[] | undefined; range: HistoryRange }) {
  const span = RANGE_SPAN[range];
  // The span ends at the newest point (render stays pure: no clock read here).
  const to = points?.[points.length - 1]?.[0] ?? 0;
  const past = points?.reduce<Point | null>((best, p) => (!best || p[1] > best[1] ? p : best), null);
  // The big number is the current sample; the peak must never sit below it, so a current reading above the history is the peak ("just now").
  const current = app.usage?.cpuPercent;
  const nowIsPeak = current !== undefined && (!past || current >= past[1]);
  const peak = nowIsPeak ? ([to, current] as Point) : past;
  const note = !points ? `Reading the last ${span.words}…` : nowIsPeak ? `Peak ${formatPercent(current)} just now` : peak ? `Peak ${formatPercent(peak[1])} ${span.day ? 'on' : 'at'} ${new Date(peak[0] * 1000).toLocaleString('en-GB', span.day ? { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' } : { hour: '2-digit', minute: '2-digit' })}` : 'No readings yet';
  return (
    <StatTile kicker={span.kicker} value={<Big value={app.usage ? app.usage.cpuPercent.toFixed(1) : '—'} unit="%" />} note={note}>
      <Sparkline tone="chart" points={points ?? []} label={`${app.name} CPU over ${span.words}`} format={(v) => formatPercent(v)} step={range === '24h' ? 300 : undefined} from={to - span.seconds} to={to} />
    </StatTile>
  );
}

function MemoryTile({ app }: { app: App }) {
  const used = app.usage?.memBytes ?? 0;
  const running = app.containers.filter((c) => c.usage);
  const limited = running.length > 0 && running.every((c) => c.memLimit);
  const limit = limited ? running.reduce((n, c) => n + (c.memLimit ?? 0), 0) : 0;
  const biggest = running.reduce<Container | null>((a, c) => (!a || (c.usage?.memBytes ?? 0) > (a.usage?.memBytes ?? 0) ? c : a), null);
  const parts = formatBytes(used).split(' ');
  const note = [limit ? `Limit ${formatBytes(limit)}` : 'No memory limit', running.length > 1 && biggest ? `${biggest.service || biggest.name} uses ${formatBytes(biggest.usage?.memBytes ?? 0)}` : ''].filter(Boolean).join(' · ');
  return (
    <StatTile kicker="Memory" value={<Big value={app.usage ? (parts[0] ?? '—') : '—'} unit={app.usage ? parts[1] : undefined} />} note={note}>
      {limit ? <Meter percent={(used / limit) * 100} label={`${formatBytes(used)} of the ${formatBytes(limit)} limit`} /> : null}
    </StatTile>
  );
}

function RecentLog({ app, onOpen }: { app: App; onOpen: () => void }) {
  const main = mainContainer(app);
  const service = main?.service || main?.name || '';
  const [lines, setLines] = useState<LogLine[] | null>(null);
  useEffect(() => {
    let alive = true;
    getAppLogs(app.slug, { service: service || undefined, tail: 6 })
      .then((tail) => alive && setLines(tail))
      .catch(() => alive && setLines([]));
    return () => {
      alive = false;
    };
  }, [app.slug, service]);
  return (
    <Card label="Recent log">
      <div className="flex items-center gap-2.5">
        <h2 className="text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">Recent log</h2>
        <span className="font-mono text-[12.5px] text-[var(--ink-2)]">{service}</span>
        <span className="flex-1" />
        <button type="button" onClick={onOpen} className="rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
          Open logs
        </button>
      </div>
      {lines && lines.length === 0 ? (
        <EmptyState kind="search" size="compact">
          Nothing in this log yet.
        </EmptyState>
      ) : (
        <div className="overflow-x-auto whitespace-pre rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-3.5 py-2.5 font-mono text-xs leading-5 text-[var(--ink-2)]">
          {(lines ?? []).map((line, index) => (
            <div key={`${line.time}-${index}`}>
              <span className="font-medium text-[var(--ink)]">{new Date(line.time).toLocaleTimeString('en-GB')}</span>
              {`  ${line.text}`}
            </div>
          ))}
          {lines ? null : 'Reading the log…'}
        </div>
      )}
    </Card>
  );
}

export function AppOverviewTab({ app, cpuDay, onOpenLogs, onShell }: { app: App; cpuDay: Point[] | undefined; onOpenLogs: (service?: string) => void; onShell: (containerId: string) => void }) {
  const [details, setDetails] = useState<string | null>(null);
  const [notice, setNotice] = useState<{ text: string; problem: boolean } | null>(null);
  const [range, setRange] = useState<HistoryRange>('24h');
  const [rangeCpu, setRangeCpu] = useState<Point[] | undefined>(undefined);
  const shown = app.containers.find((c) => c.id === details);
  const healthy = app.containers.every((c) => c.condition === 'running' && c.health !== 'unhealthy');
  const mobile = useIsMobile();
  const storage = useAppStorage(app);
  const tiles = 2 + (storage.data ? 1 : 0) + (storage.files ? 1 : 0);
  return (
    <div className="flex flex-col gap-5">
      <div className="@container">
        <div className={`grid grid-cols-2 gap-3 [&>:last-child:nth-child(odd)]:col-span-2 ${tiles === 4 ? '@[72rem]:grid-cols-4 @[72rem]:[&>:last-child:nth-child(odd)]:col-span-1' : tiles === 3 ? '@4xl:grid-cols-3 @4xl:[&>:last-child:nth-child(odd)]:col-span-1' : ''}`}>
          <CpuTile app={app} points={range === '24h' ? cpuDay : rangeCpu} range={range} />
          <MemoryTile app={app} />
          <StorageTiles storage={storage} />
        </div>
      </div>
      <AppHistoryCard app={app} range={range} onRange={setRange} onCpu={setRangeCpu} />
      <OldCopies app={app} />
      {storage.dialog}
      <Card label="Containers" className="gap-0 overflow-hidden p-0">
        <div className="px-4 pb-2.5 pt-3.5">
          <CardHeader title="Containers" meta={healthy ? 'All running' : `${app.healthy} of ${app.containers.length} healthy`} />
        </div>
        {mobile ? (
          <ul aria-label="Containers" className="flex flex-col">
            {app.containers.map((c) => (
              <li key={c.id} data-testid={`container-${c.name}`} className="flex items-center gap-2 border-t border-[var(--line)] px-4 py-3">
                <button type="button" onClick={() => setDetails(c.id)} className="flex min-h-11 min-w-0 flex-1 flex-col items-start gap-1 rounded-md text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                  <span className="flex w-full min-w-0 items-center justify-between gap-2">
                    <span className="truncate text-[14px] font-semibold text-[var(--ink)]">{c.service || c.name}</span>
                    <StatusChip status={containerStatus(c)} />
                  </span>
                  <span className="w-full truncate font-mono text-[12px] text-[var(--ink-2)]">{c.image}</span>
                  <span className="text-[12px] tabular-nums text-[var(--ink-2)]">{c.usage ? `${formatPercent(c.usage.cpuPercent)} CPU · ${formatBytes(c.usage.memBytes)}` : 'No usage yet'}</span>
                </button>
                <ContainerMenu
                  slug={app.slug}
                  container={c}
                  managed={app.managed}
                  onDetails={() => setDetails(c.id)}
                  onShell={() => onShell(c.id)}
                  onLogs={() => onOpenLogs(c.service || c.name)}
                  onNotice={(text, problem = false) => setNotice(text ? { text, problem } : null)}
                />
              </li>
            ))}
          </ul>
        ) : (
        <Table label="Containers" columns="minmax(0,1.6fr) 130px 64px 80px minmax(0,1fr) 40px" headers={['Container', 'Status', 'CPU', 'Memory', 'Ports', '']} minWidth={780}>
          {app.containers.map((c) => (
            <Row key={c.id} testId={`container-${c.name}`} onOpen={() => setDetails(c.id)}>
              <NameCell title={c.service || c.name} meta={c.image} mono onOpen={() => setDetails(c.id)} />
              <Cell>
                <StatusChip status={containerStatus(c)} />
              </Cell>
              <Cell className="tabular-nums">{c.usage ? formatPercent(c.usage.cpuPercent) : '—'}</Cell>
              <Cell className="tabular-nums">{c.usage ? formatBytes(c.usage.memBytes) : '—'}</Cell>
              <Cell>
                <Ports container={c} />
              </Cell>
              <Cell>
                <ContainerMenu
                  slug={app.slug}
                  container={c}
                  managed={app.managed}
                  onDetails={() => setDetails(c.id)}
                  onShell={() => onShell(c.id)}
                  onLogs={() => onOpenLogs(c.service || c.name)}
                  onNotice={(text, problem = false) => setNotice(text ? { text, problem } : null)}
                />
              </Cell>
            </Row>
          ))}
        </Table>
        )}
        {notice ? (
          <p role={notice.problem ? 'alert' : 'status'} className="px-4 py-2.5 text-[13px]" style={{ color: notice.problem ? 'var(--hue-red-ink)' : 'var(--ink-2)' }}>
            {notice.text}
          </p>
        ) : null}
      </Card>
      {shown ? <ContainerDialog container={shown} onClose={() => setDetails(null)} /> : null}
      {app.managed ? <UpdatesCard app={app} /> : null}
      <RecentLog app={app} onOpen={() => onOpenLogs()} />
    </div>
  );
}
