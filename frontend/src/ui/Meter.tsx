/**
 * @file Meter.tsx
 * @description The meter: a rounded track in --paper-3 with a fill that turns orange at 80% and red over 90%; as progress (a download) it keeps its colour to the end.
 * Used by: the stat tiles, the Disks card and App detail.
 */
import { clampPercent, meterLevel, METER_FILL } from './meterLevel';

interface MeterProps {
  /** 0 to 100. */
  percent: number;
  /** What the meter measures, for screen readers ("data1, 61 percent used"). */
  label: string;
  size?: 'sm' | 'lg';
  /** Something on its way to 100, so a full track is good news: no warning colours. */
  progress?: boolean;
  className?: string;
}

const TRACK = 'flex w-full gap-0.5 overflow-hidden rounded-full bg-[var(--paper-3)]';

export function Meter({ percent, label, size = 'sm', progress = false, className = '' }: MeterProps) {
  const value = clampPercent(percent);
  const level = progress ? 'normal' : meterLevel(value);
  return (
    <div
      role={progress ? 'progressbar' : 'meter'}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(value)}
      data-level={level}
      className={`${TRACK} ${size === 'lg' ? 'h-2.5' : 'h-1.5'} ${className}`}
    >
      <i className="block h-full rounded-full motion-safe:transition-[width] motion-safe:duration-300" style={{ width: `${value}%`, background: METER_FILL[level] }} />
    </div>
  );
}
