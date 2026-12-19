/**
 * @file SpaceBar.tsx
 * @description A disk's space as Frameer's SegmentBar with Yard's kinds: each kind in its colour, bytes as sizes in the description. Hovering or focusing a segment reports the SpaceSegment through `onActive`, so the caller can show "Files 7.2 TB" in its own label line.
 * Used by: the Disks page, Overview and the app's data section.
 */
import { formatBytes } from '@/lib/format';
import { SegmentBar } from '@frameer/components/ui/SegmentBar';
import { barSegmentOf, spaceLevel, usedBytes, type SpaceSegment } from './kinds';

type BarOf = ReturnType<typeof barSegmentOf>;

export type SpaceBarHeight = 6 | 8 | 10 | 14;

interface SpaceBarProps {
  segments: readonly SpaceSegment[];
  /** The disk's size in bytes. */
  total: number;
  height?: SpaceBarHeight;
  /** What the meter measures, for screen readers. */
  label?: string;
  /** The segment under the pointer or focus, or null when none is. */
  onActive?: (segment: SpaceSegment | null) => void;
  className?: string;
}

export function SpaceBar({ segments, total, height = 8, label = 'Space used', onActive, className }: SpaceBarProps) {
  return (
    <SegmentBar
      segments={segments.map(barSegmentOf)}
      total={total}
      height={height}
      label={label}
      format={formatBytes}
      level={spaceLevel(usedBytes(segments), total)}
      onActive={onActive ? (s: BarOf | null) => onActive(s ? s.segment : null) : undefined}
      className={className}
    />
  );
}
