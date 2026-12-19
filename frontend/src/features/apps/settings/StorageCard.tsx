/**
 * @file StorageCard.tsx
 * @description The Storage card at the top of an app's Settings tab: a row for App data and one for Files, each with a glyph tile, its name and what it is with its folder inside the app, the disk (a small jar and its name), the disk's type, the disk's space, the size and a "Move app data…" or "Move files…" button of equal width (off, with the reason, when there is nowhere to go). A note says what a move does.
 * Used by: SettingsTab.
 */
import { useId } from 'react';
import type { App } from '@/api';
import { Database, Folder } from '@/icons/chrome';
import { sizeText } from '@/lib/storageMapText';
import { Card, CardHeader } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { DiskChip, DiskSpacePill } from '@/ui/moves/diskParts';
import { useDiskKind } from '@/ui/moves/diskText';
import { FactTag } from '@frameer/components/ui/FactTag';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { noMoveReason, type StoragePart, type StorageRole } from '../storage/appStorage';
import { useAppStorage, type AppStorageView } from '../storage/useAppStorage';

function Row({ role, part, storage }: { role: StorageRole; part: StoragePart; storage: AppStorageView }) {
  const kind = useDiskKind(part.disk?.serial);
  const size = sizeText(part.bytes, part.state, part.error);
  const [value, unit] = part.bytes === null ? [size.text, undefined] : size.text.split(' ');
  const targets = role === 'files' ? storage.filesTargets : storage.dataTargets;
  const reason = noMoveReason(role, part, targets, storage.labelled);
  const why = useId();
  const Icon = role === 'files' ? Folder : Database;
  return (
    <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2 border-t border-[var(--line)] px-3.5 py-3 first:border-t-0" data-testid={`storage-${role}`}>
      <GlyphTile size={40}>
        <Icon className="h-5 w-5" aria-hidden="true" />
      </GlyphTile>
      <div className="flex min-w-[140px] flex-1 flex-col gap-0.5">
        <b className="text-sm font-semibold text-[var(--ink)]">{role === 'files' ? 'Files' : 'App data'}</b>
        <span className="text-xs text-[var(--ink-2)]">
          {role === 'files' ? 'What you put in' : 'Settings and database'}
          {part.folders.length > 0 ? (
            <>
              {' · '}
              <span className="font-mono">{part.folders.join(', ')}</span>
            </>
          ) : null}
        </span>
      </div>
      {part.disk ? <DiskChip disk={part.disk} /> : null}
      {kind ? <FactTag>{kind}</FactTag> : null}
      {part.disk ? <DiskSpacePill disk={part.disk} /> : null}
      <span className="w-[72px] text-right text-[15px] font-semibold tabular-nums text-[var(--ink)]" title={size.title}>
        {value}
        {unit ? <small className="ml-0.5 text-xs font-medium text-[var(--ink-2)]">{unit}</small> : null}
      </span>
      <button type="button" className={`${OUTLINE_BUTTON} w-[150px]`} disabled={!!reason} title={reason ?? undefined} aria-describedby={reason ? why : undefined} onClick={() => storage.startMove(role)}>
        {role === 'files' ? 'Move files…' : 'Move app data…'}
      </button>
      {reason ? (
        <span id={why} className="sr-only">
          {reason}
        </span>
      ) : null}
    </div>
  );
}

export function StorageCard({ app }: { app: App }) {
  const storage = useAppStorage(app);
  if (!storage.data && !storage.files) return null;
  return (
    <Card label="Storage" className="gap-3.5 p-5">
      <CardHeader title="Storage" meta={`What ${app.name} keeps, and on which disk`} />
      <div className="flex flex-col overflow-hidden rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] [--icon-bg:var(--paper-2)]">
        {storage.data ? <Row role="data" part={storage.data} storage={storage} /> : null}
        {storage.files ? <Row role="files" part={storage.files} storage={storage} /> : null}
      </div>
      <p className="text-[12.5px] text-[var(--ink-2)]">A move copies everything to the other disk, checks it and switches {app.name} over; the app stops only for the last pass. The old copy stays until you remove it.</p>
      {storage.dialog}
    </Card>
  );
}
