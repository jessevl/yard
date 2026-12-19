/**
 * @file StorageSection.tsx
 * @description An app's Storage in the side panel: one compact card with a row for App data and one for Files (glyph tile, name, "on <disk> · <backup word>", size), two equal buttons "Move app data…" and "Move files…" (off, with the reason, when there is nowhere to go), the hint when its files are on an Apps-only disk while a Files disk exists (an app whose files are still inside `./data` shows Files too, and its Move files splits them out of the app data), and "Folders inside the app" as a disclosure (the path inside the app and what it holds). Nothing truncates at the panel's width: rows wrap.
 * Used by: AppPanel.
 */
import { useId, useState } from 'react';
import type { App } from '@/api';
import { Database, Folder, HardDrive } from '@/icons/chrome';
import { sizeText, filesHint, placesOfApp } from '@/lib/storageMapText';
import { useStorageMap } from '@/lib/useStorageMap';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection } from '@/ui/Property';
import { KindTag } from '@/ui/space/KindTag';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { backupWord, noMoveReason, type StoragePart, type StorageRole } from './appStorage';
import { useAppStorage, type AppStorageView } from './useAppStorage';

function Row({ role, part }: { role: StorageRole; part: StoragePart }) {
  const word = backupWord(part.backup);
  const size = sizeText(part.bytes, part.state, part.error);
  const [value, unit] = part.bytes === null ? [size.text, undefined] : size.text.split(' ');
  const Icon = role === 'files' ? Folder : Database;
  return (
    <div className="flex items-center gap-[11px] border-t border-[var(--line)] px-3 py-[11px] first:border-t-0" data-testid={`place-${role}`}>
      <GlyphTile size={30}>
        <Icon className="h-4 w-4" aria-hidden="true" />
      </GlyphTile>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <b className="text-[13.5px] font-semibold text-[var(--ink)]">{role === 'files' ? 'Files' : 'App data'}</b>
        <span className="flex flex-wrap items-center gap-x-1.5 text-xs text-[var(--ink-2)]">
          <span>
            on {part.disk?.name ?? '…'}
            {part.inFolder ? <span data-testid="in-folder"> · in {part.inFolder}</span> : null}
          </span>
          {word ? (
            <>
              <span aria-hidden="true">·</span>
              <StatusWord tone={word.tone}>{word.text}</StatusWord>
            </>
          ) : null}
        </span>
      </div>
      <span className="flex-shrink-0 text-[13px] font-semibold tabular-nums text-[var(--ink)]" title={size.title}>
        {value}
        {unit ? <small className="ml-0.5 text-[11px] font-medium text-[var(--ink-2)]">{unit}</small> : null}
      </span>
    </div>
  );
}

function Folders({ storage }: { storage: AppStorageView }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  if (storage.folders.length === 0) return null;
  return (
    <>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((on) => !on)}
        className="self-start rounded-sm text-[12.5px] text-[var(--ink-2)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
      >
        Folders inside the app {open ? '▾' : '▸'}
      </button>
      {open ? (
        <ul id={id} className="m-0 flex list-none flex-col gap-1.5 p-0 pl-0.5">
          {storage.folders.map((f) => (
            <li key={f.destination} className="flex flex-wrap items-center gap-x-2 gap-y-1" data-testid={`mount-${f.destination}`}>
              <span className="break-all font-mono text-xs text-[var(--ink-2)]">{f.destination}</span>
              <span aria-hidden="true" className="text-[var(--ink-2)]">
                →
              </span>
              <KindTag kind={f.kind}>{f.label}</KindTag>
            </li>
          ))}
        </ul>
      ) : null}
    </>
  );
}

export function StorageSection({ app }: { app: App }) {
  const storage = useAppStorage(app);
  const { map } = useStorageMap();
  const places = placesOfApp(map, app.slug, app.name);
  const hint = filesHint(map, places);
  const { data, files } = storage;
  const dataWhy = noMoveReason('data', data, storage.dataTargets, storage.labelled);
  const filesWhy = noMoveReason('files', files, storage.filesTargets, storage.labelled);
  return (
    <PanelSection title="Storage">
      {!data && !files ? <PanelNote>This app keeps nothing on your disks.</PanelNote> : null}
      {data || files ? (
        <div className="flex flex-col overflow-hidden rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] [--icon-bg:var(--paper-2)]">
          {data ? <Row role="data" part={data} /> : null}
          {files ? <Row role="files" part={files} /> : null}
          <div className="grid grid-cols-2 gap-1.5 border-t border-[var(--line)] px-3 pb-3 pt-2.5">
            {data ? (
              <button type="button" className={`${OUTLINE_BUTTON} px-2 text-[12.5px] ${files ? '' : 'col-span-2'}`} disabled={!!dataWhy} title={dataWhy ?? undefined} onClick={() => storage.startMove('data')}>
                Move app data…
              </button>
            ) : null}
            {files ? (
              <button type="button" className={`${OUTLINE_BUTTON} px-2 text-[12.5px] ${data ? '' : 'col-span-2'}`} disabled={!!filesWhy} title={filesWhy ?? undefined} onClick={() => storage.startMove('files')}>
                Move files…
              </button>
            ) : null}
          </div>
        </div>
      ) : null}
      {dataWhy && data ? <PanelNote>App data: {dataWhy}</PanelNote> : null}
      {filesWhy && files ? <PanelNote>Files: {filesWhy}</PanelNote> : null}
      {hint ? (
        <p className="flex items-center gap-2 rounded-[13px] bg-[var(--paper-2)] px-3 py-2 text-[12.5px] text-[var(--ink)]" data-testid="files-hint">
          <HardDrive className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
          <span className="min-w-0 flex-1">{hint}</span>
        </p>
      ) : null}
      <Folders storage={storage} />
      {storage.dialog}
    </PanelSection>
  );
}
