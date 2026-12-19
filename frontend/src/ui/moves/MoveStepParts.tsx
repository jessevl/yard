/**
 * @file MoveStepParts.tsx
 * @description The pieces of the move dialog's steps: the "From" box (a glyph tile, the folder, tags for its files and size, its path) and the "To" choices, radio cards with a jar, the disk's use and a space pill; a disk that cannot be chosen is listed dimmed with the reason in words. The radios are real inputs, so the arrow keys move between them.
 * Used by: MovePlanDialog.
 */
import { useId } from 'react';
import type { Move, MoveRepoint, MoveUseFolder } from '@/api';
import { Folder } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { baseName } from '@/lib/moveText';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { FactTag } from '@frameer/components/ui/FactTag';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { DiskSpacePill, MapDiskJar } from './diskParts';
import { useDiskKind } from './diskText';
import { usesText, type DiskChoice } from './moveChoices';

/** What is copied: the folder's name, how many files and how big, and where it is now. */
export function FromBox({ move }: { move: Move }) {
  const plan = move.plan;
  const items = plan?.items ?? [];
  const only = items.length === 1 ? items[0] : undefined;
  const name = only ? baseName(only.source) : `${items.length} folders`;
  return (
    <div className="flex items-center gap-3.5 rounded-[18px] border border-[var(--line)] bg-[var(--paper)] p-3.5" data-testid="move-from">
      <GlyphTile size={40}>
        <Folder className="h-5 w-5" aria-hidden="true" />
      </GlyphTile>
      <div className="flex min-w-0 flex-col gap-1.5">
        <b className="truncate text-[15px] font-semibold text-[var(--ink)]">{name}</b>
        <span className="flex flex-wrap gap-1.5">
          <FactTag>{(plan?.files ?? 0).toLocaleString('en-GB')} files</FactTag>
          <FactTag>{formatBytes(plan?.bytes ?? 0)}</FactTag>
        </span>
        {only ? <span className="break-all font-mono text-[11.5px] text-[var(--ink-2)]">{only.source}</span> : null}
      </div>
    </div>
  );
}

function ChoiceCard({ choice, name, checked, busy, onPick }: { choice: DiskChoice; name: string; checked: boolean; busy: boolean; onPick: () => void }) {
  const { disk, reason } = choice;
  const kind = useDiskKind(disk.serial);
  return (
    <label
      className={`flex min-w-0 items-center gap-3 rounded-2xl border px-3 py-2.5 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-[var(--coral-line)] ${
        checked ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)]'
      } ${reason ? 'opacity-60' : 'cursor-pointer hover:bg-[var(--hover)]'}`}
    >
      <input type="radio" name={name} className="sr-only" checked={checked} disabled={!!reason || busy} onChange={onPick} aria-label={disk.name} />
      <MapDiskJar disk={disk} size={30} />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <b className="truncate text-sm font-semibold text-[var(--ink)]">{disk.name}</b>
        <span className="text-[12.5px] text-[var(--ink-2)]">{reason ?? [usesText(disk), kind].filter(Boolean).join(' · ')}</span>
      </span>
      {reason ? null : <DiskSpacePill disk={disk} />}
    </label>
  );
}

export function ToChoices({ choices, selected, busy, onPick }: { choices: readonly DiskChoice[]; selected: string; busy: boolean; onPick: (serial: string) => void }) {
  const name = useId();
  return (
    <div role="radiogroup" aria-label="Move to which disk" className="flex flex-col gap-1.5">
      {choices.map((c) => (
        <ChoiceCard key={c.disk.serial} choice={c} name={name} checked={c.disk.serial === selected} busy={busy} onPick={() => onPick(c.disk.serial)} />
      ))}
    </div>
  );
}

/** The apps a folder move points at the new place: Yard stops them for the end of the copy and checks they start again. */
export function RepointList({ repoints }: { repoints: readonly MoveRepoint[] }) {
  if (repoints.length === 0) return null;
  return (
    <div className="flex flex-col gap-1.5 rounded-2xl bg-[var(--paper-2)] px-3 py-2.5 text-[13px]" data-testid="move-repoints">
      <p className="m-0 text-[var(--ink-2)]">Yard stops these apps, points them at the new place and checks they start:</p>
      <ul aria-label="Apps that use this folder" className="m-0 flex list-none flex-wrap gap-1.5 p-0">
        {repoints.map((r) => (
          <li key={r.app}>
            <FactTag>{r.name}</FactTag>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Offered when the files of an app are used by more than the app: the folder's move takes every app along. */
export function UseFolderOffer({ folder, disabled, onUse }: { folder: MoveUseFolder; disabled: boolean; onUse: () => void }) {
  return (
    <button type="button" className={OUTLINE_BUTTON} disabled={disabled} onClick={onUse}>
      Move {folder.name} instead
    </button>
  );
}
