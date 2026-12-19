/**
 * @file JobWhatStep.tsx
 * @description The What step of New backup: the chosen apps and folders as rows with their sizes (an app also says how it is copied, and under it what comes along: its own files folder with a switch, and the other folders it uses with Add, AppFolderRows), "Add a share, folder or app" which opens the picker (JobPicker), and FactTags with the counts and the total size when the storage map knows it. Yard's own settings are a row too.
 * Used by: JobEditor.
 */
import { Fragment, useState } from 'react';
import type { App, Consistency, Coverage, StorageMap } from '@/api';
import { Database, Folder, Plus, Shield, X } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { AppIcon } from '@/ui/controls';
import { INPUT_CLASS } from '@/ui/fields';
import { FactTag } from '@frameer/components/ui/FactTag';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { CONSISTENCY, chosenTotal, copyWords, sourceFacts } from './backupViews';
import { AppFolderRows } from './AppFolderRows';
import { appFoldersOf, filesBroughtBy } from './appFolders';
import { JobPicker } from './JobPicker';
import { folderChoices } from './pickerChoices';
import { foldersOf, type JobDraft } from './jobForm';


interface Props {
  draft: JobDraft;
  apps: readonly App[];
  map: StorageMap | null;
  coverage: Coverage | null;
  startOpen: boolean;
  onApp: (slug: string, on: boolean) => void;
  onCopy: (slug: string, how: Consistency) => void;
  /** Takes the app's own files folders into this backup or leaves them out. */
  onFiles: (slug: string, on: boolean) => void;
  onFolders: (text: string) => void;
  onSettings: (on: boolean) => void;
}

function Row({ icon, name, line, size, children }: { icon: React.ReactNode; name: string; line: string; size: string; children?: React.ReactNode }) {
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-3 border-t border-[var(--line)] px-3.5 py-2.5 first:border-t-0">
      {icon}
      <span className="min-w-0 flex-[1_1_160px]">
        <span className="block truncate text-[13.5px] font-[650] text-[var(--ink)]">{name}</span>
        <span className="block truncate text-xs text-[var(--ink-2)]">{line}</span>
      </span>
      {children}
      <span className="text-[12.5px] tabular-nums text-[var(--ink-2)]">{size}</span>
    </li>
  );
}

export function JobWhatStep({ draft, apps, map, coverage, startOpen, onApp, onCopy, onFiles, onFolders, onSettings }: Props) {
  const [open, setOpen] = useState(startOpen);
  const chosen = apps.filter((a) => a.slug in draft.apps);
  const folders = foldersOf(draft.folders);
  const known = new Map(folderChoices(map).map((c) => [c.path, c]));
  const places = chosen.length + folders.length + (draft.settings ? 1 : 0);
  const total = chosenTotal(
    map,
    chosen.map((a) => a.slug),
    [...folders, ...filesBroughtBy(coverage, chosen.map((a) => a.slug), draft.skipFiles)],
  );
  const addFolder = (path: string) => onFolders([...folders, path].join('\n'));

  return (
    <div className="flex flex-col gap-3">
      <ul className="m-0 flex list-none flex-col overflow-hidden rounded-2xl border border-[var(--line)] bg-[var(--paper)] p-0">
        {chosen.map((app) => {
          const bytes = sourceFacts(map, 'app', app.slug).bytes;
          return (
            <Fragment key={app.slug}>
              <Row
                icon={
                  app.icon ? (
                    <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" app={app} />
                  ) : (
                    <GlyphTile size={30}>
                      <Database className="h-4 w-4" />
                    </GlyphTile>
                  )
                }
                name={app.name}
                line={copyWords(draft.apps[app.slug] ?? 'auto')}
                size={bytes !== null ? formatBytes(bytes) : ''}
              >
                <select
                  aria-label={`How to copy ${app.name}`}
                  value={draft.apps[app.slug]}
                  onChange={(e) => onCopy(app.slug, e.target.value as Consistency)}
                  className={`${INPUT_CLASS} !h-7 !w-auto text-[12.5px]`}
                >
                  {CONSISTENCY.map((c) => (
                    <option key={c.value} value={c.value}>
                      {c.label}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  className="grid h-7 w-7 place-items-center rounded-full text-[var(--ink-2)] hover:bg-[var(--hover)]"
                  aria-label={`Remove ${app.name}`}
                  onClick={() => onApp(app.slug, false)}
                >
                  <X className="h-4 w-4" aria-hidden="true" />
                </button>
              </Row>
              <li className="px-3.5 pb-1.5">
                <AppFolderRows
                  appName={app.name}
                  folders={appFoldersOf(coverage, app.slug)}
                  map={map}
                  skipped={draft.skipFiles.includes(app.slug)}
                  chosen={folders}
                  onFiles={(on) => onFiles(app.slug, on)}
                  onAddFolder={addFolder}
                />
              </li>
            </Fragment>
          );
        })}
        {folders.map((folder) => {
          const bytes = sourceFacts(map, 'folder', folder).bytes;
          return (
            <Row
              key={folder}
              icon={
                <GlyphTile size={30}>
                  <Folder className="h-4 w-4" />
                </GlyphTile>
              }
              name={known.get(folder)?.name ?? folder.split('/').filter(Boolean).pop() ?? folder}
              line={known.has(folder) ? `On ${known.get(folder)?.disk}` : folder}
              size={bytes !== null ? formatBytes(bytes) : ''}
            />
          );
        })}
        {draft.settings ? (
          <Row
            icon={
              <GlyphTile size={30}>
                <Shield className="h-4 w-4" />
              </GlyphTile>
            }
            name="Yard’s own settings"
            line="Database, compose files, users"
            size=""
          >
            <button
              type="button"
              className="grid h-7 w-7 place-items-center rounded-full text-[var(--ink-2)] hover:bg-[var(--hover)]"
              aria-label="Remove Yard’s own settings"
              onClick={() => onSettings(false)}
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          </Row>
        ) : null}
        <li className="border-t border-[var(--line)] first:border-t-0">
          <button
            type="button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            className="flex w-full items-center gap-2.5 px-3.5 py-3 text-left text-[13.5px] font-medium text-[var(--coral-ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            Add a share, folder or app
          </button>
        </li>
      </ul>
      {open ? <JobPicker draft={draft} apps={apps} map={map} coverage={coverage} onApp={onApp} onFolders={onFolders} onSettings={onSettings} /> : null}
      {places > 0 ? (
        <div className="flex flex-wrap gap-2">
          <FactTag>
            {places} {places === 1 ? 'place' : 'places'}
          </FactTag>
          {total !== null ? <FactTag>{formatBytes(total)}</FactTag> : null}
        </div>
      ) : null}
    </div>
  );
}
