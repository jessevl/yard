/**
 * @file RestoreChart.tsx
 * @description The restore-point bars: how much data changed in each of the last restore points, oldest to newest, quiet bars with the chosen point in coral. Each bar is a button that chooses that point, so the chart is also a way to pick one; the aria-label of the strip sums it up and every bar names its time and size.
 * Used by: RestorePanel.
 */
import type { RestorePoint } from '@/api';
import { formatBytes, formatDateTime } from '@/lib/format';

const MAX_BARS = 20;

export function RestoreChart({ points, chosen, onChoose }: { points: readonly RestorePoint[]; chosen: string; onChoose: (id: string) => void }) {
  // `points` arrive newest first; the chart reads left to right in time.
  const bars = points.slice(0, MAX_BARS).reverse();
  if (bars.length < 2) return null;
  const peak = Math.max(1, ...bars.map((p) => p.added));
  return (
    <div role="group" aria-label={`Changed data in the last ${bars.length} restore points, largest ${formatBytes(peak)}`} className="flex h-10 items-end gap-[3px]" data-testid="restore-chart">
      {bars.map((p) => (
        <button
          key={p.id}
          type="button"
          onClick={() => onChoose(p.id)}
          aria-pressed={p.id === chosen}
          aria-label={`${formatDateTime(p.time)}, ${formatBytes(p.added)} changed`}
          title={`${formatDateTime(p.time)} · ${formatBytes(p.added)} changed`}
          className="flex h-full flex-1 items-end rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
        >
          <span className="block w-full rounded-t-[3px]" style={{ height: `${Math.max(6, (p.added / peak) * 100)}%`, background: p.id === chosen ? 'var(--coral)' : 'var(--line-2)' }} />
        </button>
      ))}
    </div>
  );
}
