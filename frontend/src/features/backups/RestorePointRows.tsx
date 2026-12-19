/**
 * @file RestorePointRows.tsx
 * @description The From step's restore points as radio rows: the time, where it is read from, a "before an update" note and how much changed. The newest few show; "Show all" opens the rest. The chosen row is coral.
 * Used by: RestorePanel.
 */
import { useState } from 'react';
import type { RestorePoint } from '@/api';
import { formatBytes, formatDateTime } from '@/lib/format';

const FIRST = 3;

export function RestorePointRows({ points, chosen, from, onChoose }: { points: readonly RestorePoint[]; chosen: string; from: string; onChoose: (id: string) => void }) {
  const [all, setAll] = useState(false);
  const shown = all ? points : points.slice(0, Math.max(FIRST, points.findIndex((p) => p.id === chosen) + 1));
  const hidden = points.length - shown.length;
  return (
    <div role="radiogroup" aria-label="Restore point" className="overflow-hidden rounded-2xl border border-[var(--line)] bg-[var(--paper)]">
      {shown.map((p) => (
        <label
          key={p.id}
          className={`flex min-w-0 cursor-pointer flex-wrap items-center gap-x-3 gap-y-0.5 border-t border-[var(--line)] px-3.5 py-2.5 text-[13px] first:border-t-0 ${p.id === chosen ? 'bg-[var(--coral-soft)]' : 'hover:bg-[var(--hover)]'}`}
        >
          <input type="radio" name="restore-point" checked={p.id === chosen} onChange={() => onChoose(p.id)} className="h-4 w-4 accent-[var(--coral-strong)]" />
          <span className="min-w-0 flex-1">
            <span className="block font-[550] text-[var(--ink)]">{formatDateTime(p.time)}</span>
            <span className="block text-xs text-[var(--ink-2)]">
              {from}
              {p.preUpdate ? `${from ? ' · ' : ''}before an update` : ''}
            </span>
          </span>
          <span className="text-[12.5px] tabular-nums text-[var(--ink-2)]">{p.added > 0 ? `${formatBytes(p.added)} changed` : p.bytes ? formatBytes(p.bytes) : ''}</span>
        </label>
      ))}
      {hidden > 0 || all ? (
        <div className="flex items-center justify-between gap-3 border-t border-[var(--line)] px-3.5 py-2.5 text-[13px] text-[var(--ink-2)]">
          <span>{points.length} restore points</span>
          <button
            type="button"
            className="rounded-sm font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
            onClick={() => setAll(!all)}
          >
            {all ? 'Show fewer' : 'Show all'}
          </button>
        </div>
      ) : null}
    </div>
  );
}
