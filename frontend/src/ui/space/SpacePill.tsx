/**
 * @file SpacePill.tsx
 * @description The space pill: Frameer's FreePill with Yard's kinds and byte sizes ("2.7 TB free / 8 TB"). From 80% used the border and the free text turn orange, over 90% red.
 * Used by: the Disks page and Overview.
 */
import { formatBytes } from '@/lib/format';
import { FreePill } from '@frameer/components/ui/FreePill';
import { barSegmentOf, spaceLevel, usedBytes, type SpaceSegment } from './kinds';

export function SpacePill({ segments, total, className = '' }: { segments: readonly SpaceSegment[]; total: number; className?: string }) {
  const used = usedBytes(segments);
  return (
    <FreePill
      segments={segments.map(barSegmentOf)}
      total={total}
      free={formatBytes(Math.max(0, total - used))}
      size={formatBytes(total)}
      level={spaceLevel(used, total)}
      className={className}
    />
  );
}
