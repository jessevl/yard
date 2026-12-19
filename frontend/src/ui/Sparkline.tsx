/**
 * @file Sparkline.tsx
 * @description The stat tile's sparkline: a 36 px SVG line over a hairline base, coral for the tile's main figure and ink-2 otherwise. Hovering shows the value at that time in a small readout; the aria-label sums the line up (range and extremes), so it means something without a pointer.
 * Used by: the Overview's stat tiles and App detail.
 */
import { useId, useMemo, useState, type PointerEvent } from 'react';
import type { Point } from '@/api';
import { fitScale, nearestIndex, segmentsOf, xOf } from './chartScale';

const W = 200;
const H = 36;

interface SparklineProps {
  points: readonly Point[];
  /** What the line shows ("CPU over the last hour"); the extremes are added to it. */
  label: string;
  format: (value: number) => string;
  /** Expected seconds between points, so missing points break the line. */
  step?: number;
  /** Fixed bounds (CPU: 0 to 100 would flatten it, so tiles usually leave these out). */
  min?: number;
  max?: number;
  /** The window, so a line that starts late starts at the right place. */
  from?: number;
  to?: number;
  tone?: 'coral' | 'ink' | 'chart';
}

function clock(time: number): string {
  return new Date(time * 1000).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
}

export function Sparkline({ points, label, format, step, min, max, from, to, tone = 'coral' }: SparklineProps) {
  const [hover, setHover] = useState(-1);
  const readoutId = useId();
  const scale = useMemo(() => fitScale(points, { width: W, height: H, min, max, from, to, pad: 2 }), [points, min, max, from, to]);
  const segments = useMemo(() => segmentsOf(points, scale, step), [points, scale, step]);
  const values = points.map((point) => point[1]);
  const summary = values.length ? `${label}, between ${format(Math.min(...values))} and ${format(Math.max(...values))}` : `${label}: no readings yet`;
  const point = hover >= 0 ? points[hover] : undefined;

  const onMove = (event: PointerEvent<SVGSVGElement>) => {
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width === 0) return;
    setHover(nearestIndex(points, scale, ((event.clientX - rect.left) / rect.width) * W));
  };

  return (
    <div className="relative">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        role="img"
        aria-label={summary}
        className="block h-9 w-full overflow-visible"
        onPointerMove={onMove}
        onPointerLeave={() => setHover(-1)}
      >
        <line x1="0" y1={H - 1} x2={W} y2={H - 1} stroke="var(--line)" strokeWidth="1" vectorEffect="non-scaling-stroke" />
        {tone === 'chart'
          ? segments.map((segment) => {
              // The area under the line, in the chart token at low weight, like the Resources charts.
              const pairs = segment.trim().split(/\s+/);
              const firstX = pairs[0]?.split(',')[0];
              const lastX = pairs[pairs.length - 1]?.split(',')[0];
              return <polygon key={`area-${segment}`} points={`${segment} ${lastX},${H - 1} ${firstX},${H - 1}`} fill="var(--chart-1)" fillOpacity="0.1" stroke="none" />;
            })
          : null}
        {segments.map((segment) => (
          <polyline
            key={segment}
            points={segment}
            fill="none"
            stroke={tone === 'coral' ? 'var(--coral)' : tone === 'chart' ? 'var(--chart-1)' : 'var(--ink-2)'}
            strokeWidth={tone === 'chart' ? '1.5' : '2'}
            strokeLinejoin="round"
            strokeLinecap="round"
            vectorEffect="non-scaling-stroke"
          />
        ))}
        {point ? <line x1={xOf(scale, point[0])} x2={xOf(scale, point[0])} y1="0" y2={H} stroke="var(--line-2)" strokeWidth="1" vectorEffect="non-scaling-stroke" /> : null}
      </svg>
      {point ? (
        <span
          id={readoutId}
          role="status"
          className="pointer-events-none absolute -top-7 z-10 -translate-x-1/2 whitespace-nowrap rounded-[var(--radius-tab)] bg-[var(--ink)] px-2 py-1 text-[11px] tabular-nums text-[var(--paper)]"
          style={{ left: `${Math.min(85, Math.max(15, (xOf(scale, point[0]) / W) * 100))}%` }}
        >
          {clock(point[0])} · {format(point[1])}
        </span>
      ) : null}
    </div>
  );
}
