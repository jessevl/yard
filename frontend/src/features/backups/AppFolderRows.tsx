/**
 * @file AppFolderRows.tsx
 * @description Under a chosen app in New backup: what comes along and what does not, said on the row itself. The app's own files folder ("Drift files") is a row with a switch, on by default, that says what a restore brings back either way. Each other Yard folder the app uses ("Media stack") is a row that says it is not part of the app's backup, with Add to put the folder itself into this backup, or "Also in this backup" when it is.
 * Used by: JobWhatStep.
 */
import type { ReactNode } from 'react';
import type { FolderRef, StorageMap } from '@/api';
import { Folder, Plus } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { SwitchButton } from '@/ui/moves/SwitchButton';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { sourceFacts } from './backupViews';
import type { AppFolderSet } from './appFolders';

interface Props {
  appName: string;
  folders: AppFolderSet;
  map: StorageMap | null;
  /** The app's own files are left out of this backup. */
  skipped: boolean;
  /** Folders already chosen in this backup. */
  chosen: readonly string[];
  onFiles: (on: boolean) => void;
  onAddFolder: (path: string) => void;
}

function SubRow({ folder, map, line, children }: { folder: FolderRef; map: StorageMap | null; line: string; children?: ReactNode }) {
  const bytes = sourceFacts(map, 'folder', folder.path).bytes;
  return (
    <li className="flex min-w-0 items-center gap-3 py-2 pl-1 sm:pl-[42px]">
      <GlyphTile size={30}>
        <Folder className="h-4 w-4" />
      </GlyphTile>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13px] font-[600] text-[var(--ink)]">
          {folder.name}
          {bytes !== null ? <span className="font-normal tabular-nums text-[var(--ink-2)]"> · {formatBytes(bytes)}</span> : null}
        </span>
        <span className="block text-xs text-[var(--ink-2)]">{line}</span>
      </span>
      {children ? <span className="flex flex-shrink-0 items-center">{children}</span> : null}
    </li>
  );
}

export function AppFolderRows({ appName, folders, map, skipped, chosen, onFiles, onAddFolder }: Props) {
  if (folders.files.length === 0 && folders.uses.length === 0) return null;
  return (
    <ul aria-label={`What comes with ${appName}`} className="m-0 flex w-full list-none flex-col p-0">
      {folders.files.map((f) => (
        <SubRow
          key={f.path}
          folder={f}
          map={map}
          line={skipped ? `Left out. Restoring ${appName} brings back its data, not these files.` : `Comes with ${appName}: a restore brings these back too.`}
        >
          <SwitchButton checked={!skipped} onChange={onFiles} label={`Back up ${f.name} with ${appName}`} />
        </SubRow>
      ))}
      {folders.uses.map((f) =>
        chosen.includes(f.path) ? (
          <SubRow key={f.path} folder={f} map={map} line={`${appName} uses this folder. Also in this backup, as a folder.`} />
        ) : (
          <SubRow key={f.path} folder={f} map={map} line={`${appName} uses this folder. It is not part of ${appName}’s backup.`}>
            <button type="button" className={`${OUTLINE_BUTTON} !h-7 !px-2.5 text-[12.5px]`} aria-label={`Add ${f.name} to this backup`} onClick={() => onAddFolder(f.path)}>
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              Add
            </button>
          </SubRow>
        ),
      )}
    </ul>
  );
}
