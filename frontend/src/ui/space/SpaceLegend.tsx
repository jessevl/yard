/**
 * @file SpaceLegend.tsx
 * @description The legend under a space bar: a square of each kind's colour, its label and its size in bold. Words carry every kind, so colour is never alone.
 * Used by: the Disks page and the app's data section, beside SpaceBar.
 */
import { formatBytes } from '@/lib/format';
import { kindClass, spaceLevel, usedBytes, type SpaceSegment } from './kinds';

export function SpaceLegend({ segments, total, className = '' }: { segments: readonly SpaceSegment[]; total: number; className?: string }) {
  const shown = segments.filter((s) => s.bytes > 0);
  return (
    <ul className={`sp-legend ${className}`} data-level={spaceLevel(usedBytes(shown), total)}>
      {shown.map((s) => (
        <li key={s.kind} className={kindClass(s.kind)}>
          <span className="sp-sq" aria-hidden="true" />
          {s.label} <b>{formatBytes(s.bytes)}</b>
        </li>
      ))}
    </ul>
  );
}
