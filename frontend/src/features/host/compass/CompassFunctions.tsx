/**
 * @file CompassFunctions.tsx
 * @description What the apps ask of Compass: a table per function over a window (last hour, day, week or since Compass started) with requests, p50 and p95 latency, the first output of a stream, tokens in and out with the writing speed, its share of the compute, errors and cache hits, and a trend line of its requests over the chart range; a line for people waiting against background work; then the same split per app.
 * Used by: CompassPage.
 */
import type { CompassInsight, CompassRow, CompassWindow, History } from '@/api';
import { LineIcon } from '@/icons/LineIcon';
import { seriesKey } from '@/stores/compassInsightStore';
import { Card, CardHeader } from '@/ui/Card';
import { AppIcon, Segmented } from '@/ui/controls';
import { Sparkline } from '@/ui/Sparkline';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { binned, formatCount, formatMs, formatPerMin, formatShare, functionInfo, WINDOW_WORDS } from './compassText';

const WINDOWS: { value: CompassWindow; label: string }[] = [
  { value: '1h', label: '1h' },
  { value: '24h', label: '24h' },
  { value: '7d', label: '7d' },
  { value: 'start', label: 'Since start' },
];

/** A share as a short bar in the chart color and its percent. */
function ShareBar({ share, label }: { share: number; label: string }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      <span role="img" aria-label={`${label}: ${formatShare(share)} of the compute`} className="block h-1.5 min-w-[40px] flex-1 overflow-hidden rounded-full bg-[var(--paper-3)]">
        <i className="block h-full rounded-full bg-[var(--chart-1)]" style={{ width: `${Math.max(share > 0 ? 3 : 0, Math.min(100, share * 100))}%` }} />
      </span>
      <span className="w-9 text-right tabular-nums text-[var(--ink-2)]">{formatShare(share)}</span>
    </span>
  );
}

function Problems({ row }: { row: CompassRow }) {
  const n = row.errors + row.rejected;
  if (n === 0) return <span className="tabular-nums text-[var(--ink-2)]">0</span>;
  const words = `${row.errors} failed, ${row.rejected} turned away (busy)`;
  return (
    <span title={words}>
      <StatusWord tone={row.errors > 0 ? 'bad' : 'warn'}>{formatCount(n)}</StatusWord>
    </span>
  );
}

function tokens(row: CompassRow): string {
  if (row.tokensIn === 0 && row.tokensOut === 0) return row.items > 0 ? `${formatCount(row.items)} items` : '—';
  return `${formatCount(row.tokensIn)} → ${formatCount(row.tokensOut)}`;
}

/** The phone's list: one line per function with what matters most (requests, p95, problems, its share), the rest in the table on a wider screen. */
function CompactFunctions({ rows }: { rows: CompassRow[] }) {
  return (
    <ul className="flex flex-col" data-testid="compass-functions">
      {rows.map((row) => {
        const info = functionInfo(row.name);
        return (
          <li key={row.name} className="flex items-center gap-3 border-t border-[var(--line)] py-2.5 first:border-t-0" data-testid={`compass-fn-${row.name}`}>
            <span className="grid h-8 w-8 flex-shrink-0 place-items-center rounded-[var(--radius-tab)] bg-[var(--paper-2)] text-[var(--ink-2)]">
              <LineIcon name={info.icon} size={17} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate text-[13.5px] font-[550] text-[var(--ink)]">{info.label}</span>
              <span className="block truncate text-[12.5px] tabular-nums text-[var(--ink-2)]">
                {formatCount(row.requests)} · p95 {formatMs(row.p95)}
              </span>
            </span>
            {row.errors + row.rejected > 0 ? <Problems row={row} /> : null}
            <span className="w-20 flex-shrink-0">
              <ShareBar share={row.computeShare} label={info.label} />
            </span>
          </li>
        );
      })}
    </ul>
  );
}

export function CompassFunctions({ insight, trends, window, onWindow, compact = false }: { insight: CompassInsight; trends: History | null; window: CompassWindow; onWindow: (w: CompassWindow) => void; compact?: boolean }) {
  const rows = insight.functions.filter((f) => f.requests > 0 || f.inFlight > 0);
  const t = insight.totals;
  return (
    <Card label="Functions">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <CardHeader
          title="What the apps ask"
          meta={t.requests > 0 ? `${formatCount(t.requests)} requests ${WINDOW_WORDS[window]} · p95 ${formatMs(t.p95)} · ${formatShare(t.cacheHitRate)} from the cache` : WINDOW_WORDS[window]}
        />
        <span className="flex-1" />
        <Segmented label="Window" options={WINDOWS} value={window} onChange={onWindow} fillOnPhone />
      </div>
      {rows.length === 0 ? (
        <EmptyState kind="activity" size="compact">
          No app asked Compass anything {WINDOW_WORDS[window]}.
        </EmptyState>
      ) : compact ? (
        <CompactFunctions rows={rows} />
      ) : (
        <Table
          label="Functions"
          testId="compass-functions"
          columns="minmax(190px,1.7fr) 78px 70px 70px 84px 110px minmax(120px,1fr) 64px 64px 110px"
          headers={['Function', 'Requests', 'p50', 'p95', 'First words', 'Tokens in → out', 'Compute', 'Errors', 'Cache', 'Trend']}
          align={[undefined, 'right', 'right', 'right', 'right', 'right', undefined, 'right', 'right']}
          minWidth={1080}
        >
          {rows.map((row) => {
            const info = functionInfo(row.name);
            const trend = trends ? binned(trends.series[`req.${seriesKey(row.name)}`] ?? [], trends.from, trends.to) : { points: [], step: 0 };
            return (
              <Row key={row.name} testId={`compass-fn-${row.name}`}>
                <NameCell
                  icon={
                    <span className="grid h-8 w-8 flex-shrink-0 place-items-center rounded-[var(--radius-tab)] bg-[var(--paper-2)] text-[var(--ink-2)]">
                      <LineIcon name={info.icon} size={17} />
                    </span>
                  }
                  title={info.label}
                  meta={`${info.app ? `${info.app} · ` : ''}${row.name}${row.inFlight > 0 ? ` · ${row.inFlight} running` : ''}`}
                />
                <Cell align="right" className="tabular-nums">{formatCount(row.requests)}</Cell>
                <Cell align="right" className="tabular-nums">{formatMs(row.p50)}</Cell>
                <Cell align="right" className="tabular-nums">{formatMs(row.p95)}</Cell>
                <Cell align="right" className="tabular-nums text-[var(--ink-2)]">{formatMs(row.firstP50)}</Cell>
                <Cell align="right" className="tabular-nums">
                  <span title={row.tokensPerSecond > 0 ? `${row.tokensPerSecond.toFixed(1)} tokens per second` : undefined}>{tokens(row)}</span>
                </Cell>
                <Cell>
                  <ShareBar share={row.computeShare} label={info.label} />
                </Cell>
                <Cell align="right">
                  <Problems row={row} />
                </Cell>
                <Cell align="right" className="tabular-nums text-[var(--ink-2)]">{row.cached > 0 ? formatShare(row.cacheHitRate) : '—'}</Cell>
                <Cell>
                  <Sparkline points={trend.points} label={`${info.label} requests per minute`} format={formatPerMin} step={trend.step} from={trends?.from} to={trends?.to} tone="ink" />
                </Cell>
              </Row>
            );
          })}
        </Table>
      )}
      {insight.priorities.length > 0 ? (
        <p className="text-[12.5px] text-[var(--ink-2)]" data-testid="compass-priorities">
          {insight.priorities
            .map((p) => `${p.name === 'now' ? 'People waiting' : 'Background'}: ${formatCount(p.requests)} requests, p95 ${formatMs(p.p95)}`)
            .join(' · ')}
        </p>
      ) : null}
    </Card>
  );
}

export function CompassAppsUsage({ insight, window }: { insight: CompassInsight; window: CompassWindow }) {
  const rows = insight.apps.filter((a) => a.requests > 0);
  if (rows.length === 0) return null;
  return (
    <Card label="By app">
      <CardHeader title="By app" meta={`Who asked ${WINDOW_WORDS[window]}`} />
      <Table
        label="By app"
        testId="compass-apps-usage"
        columns="minmax(160px,1.4fr) 84px 76px 76px 110px minmax(140px,1.2fr) 64px"
        headers={['App', 'Requests', 'p50', 'p95', 'Tokens in → out', 'Compute', 'Errors']}
        align={[undefined, 'right', 'right', 'right', 'right', undefined, 'right']}
        minWidth={760}
      >
        {rows.map((row) => (
          <Row key={row.name}>
            <NameCell icon={<AppIcon initials={(row.label ?? row.name).slice(0, 1)} hue="gray" size="md" app={{ slug: row.name }} />} title={row.label ?? row.name} meta={`${formatShare(row.cacheHitRate)} from the cache`} />
            <Cell align="right" className="tabular-nums">{formatCount(row.requests)}</Cell>
            <Cell align="right" className="tabular-nums">{formatMs(row.p50)}</Cell>
            <Cell align="right" className="tabular-nums">{formatMs(row.p95)}</Cell>
            <Cell align="right" className="tabular-nums">{tokens(row)}</Cell>
            <Cell>
              <ShareBar share={row.computeShare} label={row.label ?? row.name} />
            </Cell>
            <Cell align="right">
              <Problems row={row} />
            </Cell>
          </Row>
        ))}
      </Table>
    </Card>
  );
}
