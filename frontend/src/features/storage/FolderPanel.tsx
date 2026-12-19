/**
 * @file FolderPanel.tsx
 * @description A folder's side panel: where it lives, its size and 30-day growth, and who uses it: apps, shares and backup jobs, each found by the folder's id or place. Actions are Share this folder (opens the Shares page with a new share for it), Rename and Remove. Shares and backups are read through the API here so the panel keeps to its own feature.
 * Used by: the Folders screen.
 */
import { useEffect } from 'react';
import { AppLink } from '@frameer/shell/AppLink';
import type { Folder as FolderRow } from '@/api';
import { Database, Folder, HardDrive, Pencil, Share2, Trash2 } from '@/icons/chrome';
import { formatBytes, formatWhen } from '@/lib/format';
import { sizeText } from '@/lib/storageMapText';
import { useFoldersStore } from '@/stores/foldersStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { Sparkline } from '@/ui/Sparkline';
import { DAY, growthText } from './diskText';
import { useFolderUses } from './useFolderUses';

interface Props {
  folder: FolderRow;
  onRename: () => void;
  onRemove: () => void;
}

export function FolderPanel({ folder, onRename, onRemove }: Props) {
  const points = useFoldersStore((s) => s.history[folder.id]);
  const loadHistory = useFoldersStore((s) => s.loadHistory);
  const uses = useFolderUses(folder);
  useEffect(() => {
    void loadHistory(folder.id);
  }, [folder.id, loadHistory]);

  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="folder-panel">
      <div className="flex flex-wrap gap-2">
        <AppLink href={`/storage/shares?open=new&folder=${encodeURIComponent(folder.id)}`} className={OUTLINE_BUTTON}>
          <Share2 className="h-4 w-4" aria-hidden="true" />
          Share this folder
        </AppLink>
        <button type="button" className={OUTLINE_BUTTON} onClick={onRename}>
          <Pencil className="h-4 w-4" aria-hidden="true" />
          Rename
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={onRemove}>
          <Trash2 className="h-4 w-4" aria-hidden="true" />
          Remove…
        </button>
      </div>

      <PanelSection title="Folder">
        <Property icon={HardDrive} label="Where">
          {folder.path ? `${folder.diskName} › ${folder.path}` : folder.diskName}
          {folder.available ? null : ' (disk not ready)'}
        </Property>
        <Property icon={Database} label="Size">
          <span className="tabular-nums" title={sizeText(folder.bytes, folder.state, folder.error).title}>
            {sizeText(folder.bytes, folder.state, folder.error).text}
          </span>
          {folder.measuredAt ? <span className="text-xs text-[var(--ink-2)]">· {formatWhen(folder.measuredAt)}</span> : null}
        </Property>
        {points && points.length > 1 ? (
          <>
            <Sparkline points={points} label={`${folder.name} over the last 30 days`} format={formatBytes} step={DAY} tone="ink" />
            <PanelNote>{growthText(points)}</PanelNote>
          </>
        ) : null}
        <details className="text-[12.5px] text-[var(--ink-2)]">
          <summary className="cursor-pointer rounded-md py-1 font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">Details</summary>
          <p className="mt-1 font-mono">{folder.abs}</p>
        </details>
      </PanelSection>

      <PanelSection title="Used by">
        <Property icon={Database} label="Apps">
          {folder.apps.length ? folder.apps.join(', ') : 'None'}
        </Property>
        <Property icon={Folder} label="Shares">
          {!uses ? '…' : uses.shares.length ? uses.shares.map((s) => <AppLink key={s.id} href={`/storage/shares?open=${encodeURIComponent(s.id)}`} className="text-[var(--coral-ink)] hover:underline">{s.name}</AppLink>) : 'None'}
        </Property>
        <Property icon={HardDrive} label="Backups">
          {!uses ? '…' : uses.jobs.length ? uses.jobs.map((j) => j.name).join(', ') : 'None'}
        </Property>
        <PanelNote>Removing a folder only forgets it. Its files stay on the disk.</PanelNote>
      </PanelSection>
    </div>
  );
}
