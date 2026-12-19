/**
 * @file LineChart.tsx
 * @description A time chart for the Resources page: one or more series over a shared window, gridlines at the floor, middle and ceiling with their values, the start, middle and end times under it, and a legend. Series take the chart colors (styles/charts.css) and are named in the legend and in the hover readout, which lists every series' value at that time, so color is never the only cue. The SVG's label sums each series up for screen readers.
 * Used by: the Resources page.
 */
import { useMemo, useState, type PointerEvent } from 'react';
import type { Point } from '@/api';
import { fitScale, niceMax,nearestIndex, segmentsOf, xOf } from './chartScale';

export interface ChartSeries {
  name: string;
  points: readonly Point[];
}

interface LineChartProps {
  title: string;
  series: readonly ChartSeries[];
  format: (value: number) => string;
  step: number;
  from: number;
  to: number;
  /** Fixed floor and ceiling (percent charts use 0 and 100). */
  min?: number;
  max?: number;
  /** The least the axis spans when it fits itself to the data (in the chart's unit), so a quiet series does not repeat one label. */
  minSpan?: number;
  /** Long ranges label days, short ones the time. */
  dayLabels?: boolean;
}

const W = 600;
const H = 160;

function timeLabel(time: number, days: boolean): string {
  const date = new Date(time * 1000);
  return days ? date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' }) : date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
}

export function LineChart({ title, series, format, step, from, to, min, max, minSpan, dayLabels = false }: LineChartProps) {
  const [hover, setHover] = useState<number | null>(null);
  const all = useMemo(() => series.flatMap((s) => s.points), [series]);
  // Fitted to the data, the top of the axis is a round number (and at least minSpan) so the three labels are distinct and tidy.
  const top = useMemo(() => {
    if (max != null || min !== 0 || all.length === 0) return max ?? undefined;
    return niceMax(Math.max(...all.map((p) => p[1]).filter(Number.isFinite), 0), minSpan);
  }, [all, max, min, minSpan]);
  const scale = useMemo(() => fitScale(all, { width: W, height: H, min, max: top, from, to, pad: 4 }), [all, min, top, from, to]);
  const drawn = useMemo(() => series.map((s) => ({ name: s.name, segments: segmentsOf(s.points, scale, step) })), [series, scale, step]);
  const empty = all.length === 0;

  const summary = empty
    ? `${title}: no readings in this range`
    : `${title}: ${series
        .filter((s) => s.points.length)
        .map((s) => {
          const values = s.points.map((p) => p[1]);
          return `${s.name} between ${format(Math.min(...values))} and ${format(Math.max(...values))}`;
        })
        .join('; ')}`;

  const onMove = (event: PointerEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width === 0 || empty) return;
    const x = ((event.clientX - rect.left) / rect.width) * W;
    const longest = series.reduce((a, b) => (b.points.length > a.points.length ? b : a));
    const index = nearestIndex(longest.points, scale, x);
    setHover(index >= 0 ? (longest.points[index]?.[0] ?? null) : null);
  };

  const ticks = [scale.max, (scale.max + scale.min) / 2, scale.min];
  const labels = ticks.map((t) => format(t));
  const readout =
    hover === null
      ? null
      : series.map((s, index) => {
          const near = s.points.reduce<Point | null>((best, p) => (best === null || Math.abs(p[0] - hover) < Math.abs(best[0] - hover) ? p : best), null);
          return { name: s.name, color: `var(--chart-${(index % 10) + 1})`, value: near && Math.abs(near[0] - hover) <= step ? format(near[1]) : '—' };
        });

  return (
    <figure className="m-0 flex min-w-0 flex-col gap-2">
      <div className="relative flex min-w-0 gap-2">
        <div className="flex w-14 flex-shrink-0 flex-col justify-between py-0.5 text-right text-[11px] tabular-nums text-[var(--ink-2)]" aria-hidden="true">
          {labels.map((label, index) => (
            <span key={index}>{index > 0 && label === labels[index - 1] ? '' : label}</span>
          ))}
        </div>
        <div className="relative min-w-0 flex-1" onPointerMove={onMove} onPointerLeave={() => setHover(null)}>
          <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={summary} className="block h-40 w-full overflow-visible">
            {[4, H / 2, H - 4].map((y) => (
              <line key={y} x1="0" x2={W} y1={y} y2={y} stroke="var(--line)" strokeWidth="1" vectorEffect="non-scaling-stroke" />
            ))}
            {drawn.map((s, index) =>
              s.segments.map((segment) => (
                <polyline key={`${s.name}-${segment.slice(0, 24)}`} points={segment} fill="none" stroke={`var(--chart-${(index % 10) + 1})`} strokeWidth="1.75" strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
              )),
            )}
            {hover !== null ? <line x1={xOf(scale, hover)} x2={xOf(scale, hover)} y1="0" y2={H} stroke="var(--line-2)" strokeWidth="1" vectorEffect="non-scaling-stroke" /> : null}
          </svg>
          {empty ? <p className="absolute inset-0 grid place-items-center text-[12.5px] text-[var(--ink-2)]">No readings in this range yet</p> : null}
          {readout && hover !== null ? (
            <div
              role="status"
              className="pointer-events-none absolute top-1 z-10 flex -translate-x-1/2 flex-col gap-0.5 whitespace-nowrap rounded-[var(--radius-tab)] bg-[var(--ink)] px-2.5 py-1.5 text-[11.5px] tabular-nums text-[var(--paper)] shadow-[var(--shadow-float)]"
              style={{ left: `${Math.min(85, Math.max(15, (xOf(scale, hover) / W) * 100))}%` }}
            >
              <span className="font-semibold">{timeLabel(hover, dayLabels)}{dayLabels ? ` ${new Date(hover * 1000).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}` : ''}</span>
              {readout.map((r) => (
                <span key={r.name} className="flex items-center gap-1.5">
                  <span className="inline-block h-0.5 w-2.5 rounded-full" style={{ background: r.color }} />
                  {r.name} {r.value}
                </span>
              ))}
            </div>
          ) : null}
        </div>
      </div>
      <div className="ml-16 flex justify-between text-[11px] tabular-nums text-[var(--ink-2)]" aria-hidden="true">
        <span>{timeLabel(scale.from, dayLabels)}</span>
        <span>{timeLabel((scale.from + scale.to) / 2, dayLabels)}</span>
        <span>{timeLabel(scale.to, dayLabels)}</span>
      </div>
      {series.length > 1 ? (
        <figcaption className="ml-16 flex flex-wrap gap-x-3.5 gap-y-1 text-[12px] text-[var(--ink-2)]">
          {series.map((s, index) => (
            <span key={s.name} className="flex items-center gap-1.5">
              <span className="inline-block h-0.5 w-3 rounded-full" style={{ background: `var(--chart-${(index % 10) + 1})` }} aria-hidden="true" />
              {s.name}
            </span>
          ))}
        </figcaption>
      ) : null}
    </figure>
  );
}
