/**
 * @file FoldersPage.tsx
 * @description The Folders screen: every folder Yard knows, each a named path on one disk, with its disk, size and the apps that use it. A row opens the folder panel (?open=<id>) with growth and what uses it; the row menu shares, renames or removes it. New folder makes the directory on a mounted disk; a folder can be renamed, and removing it only forgets it (the files stay). Shares and backups point at these folders.
 * Used by: the /storage/folders route.
 */
import { useEffect, useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { PanelContent } from '@frameer/shell/StageParts';
import { RowMenu } from '@/ui/RowMenu';
import type { Folder as FolderRow } from '@/api';
import { Folder, Plus } from '@/icons/chrome';
import { sizeText } from '@/lib/storageMapText';
import { useDisksStore } from '@/stores/disksStore';
import { useFoldersStore } from '@/stores/foldersStore';
import { CORAL_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { FolderDialog, RemoveFolderDialog } from './FolderDialogs';
import { FolderPanel } from './FolderPanel';
import { useFolderUses } from './useFolderUses';

export function FoldersPage() {
  const { folders, error, load, loadUsage } = useFoldersStore();
  const disks = useDisksStore((s) => s.list);
  const loadDisks = useDisksStore((s) => s.load);
  const [dialog, setDialog] = useState<{ kind: 'new' } | { kind: 'rename' | 'remove'; folder: FolderRow } | null>(null);

  const { id: selected, select, clear } = useSelectedRow();
  const router = useRouter({ warn: false }) as ReturnType<typeof useRouter> | null | undefined;
  const current = folders?.find((f) => f.id === selected) ?? null;

  useEffect(() => {
    void load();
    void loadDisks();
    void loadUsage();
  }, [load, loadDisks, loadUsage]);

  const targets = (disks?.disks ?? []).filter((d) => d.id && d.mounted && (d.role === 'data' || d.role === 'backup' || d.role === 'system'));

  return (
    <Page testId="folders-page">
      <PageHeader
        title="Folders"
        sub="A folder is a named place on one disk. Apps, shares and backups point at folders, so you can see and move them in one place."
        actions={
          <button type="button" className={CORAL_BUTTON} onClick={() => setDialog({ kind: 'new' })} disabled={targets.length === 0}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            New folder
          </button>
        }
      />
      <ErrorLine message={error} />
      {!folders ? (
        <p className="text-[13px] text-[var(--ink-2)]">Reading the folders…</p>
      ) : folders.length === 0 ? (
        <EmptyState kind="folder" title="No folders yet">
          {targets.length === 0 ? 'Set up a disk first; folders live on one.' : 'Make a folder on a disk, then point a share or an app at it.'}
        </EmptyState>
      ) : (
        <Table columns="minmax(160px,1.4fr) minmax(140px,1.1fr) minmax(80px,0.6fr) minmax(120px,1fr) 40px" headers={['Name', 'Where', 'Size', 'Used by', '']} label="Folders" minWidth={640} framed testId="folders-table">
          {folders.map((f) => (
            <Row key={f.id} muted={!f.available} selected={f.id === selected} onOpen={() => select(f.id)} testId={`folder-${f.name}`}>
              <NameCell onOpen={() => select(f.id)} icon={<Folder className="h-[18px] w-[18px] flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />} title={f.name} meta={f.available ? undefined : 'Disk not ready'} />
              <Cell className="truncate text-[var(--ink-2)]">{f.path ? `${f.diskName} › ${f.path}` : f.diskName}</Cell>
              <Cell className="tabular-nums">
                <span title={sizeText(f.bytes, f.state, f.error).title}>{sizeText(f.bytes, f.state, f.error).text}</span>
              </Cell>
              <Cell className="truncate text-[var(--ink-2)]">{f.apps.length ? f.apps.join(', ') : '—'}</Cell>
              <Cell>
                <RowMenu
                  label={`${f.name} actions`}
                  items={[
                    { label: 'Open', onSelect: () => select(f.id) },
                    { label: 'Share this folder', onSelect: () => router?.history.push(`/storage/shares?open=new&folder=${encodeURIComponent(f.id)}`) },
                    { label: 'Rename…', onSelect: () => setDialog({ kind: 'rename', folder: f }) },
                    { label: 'Remove…', danger: true, onSelect: () => setDialog({ kind: 'remove', folder: f }) },
                  ]}
                />
              </Cell>
            </Row>
          ))}
        </Table>
      )}
      {dialog?.kind === 'new' ? <FolderDialog disks={targets} onClose={() => setDialog(null)} /> : null}
      {dialog?.kind === 'rename' ? <FolderDialog disks={targets} folder={dialog.folder} onClose={() => setDialog(null)} /> : null}
      {current ? (
        <PanelContent title={current.name}>
          <FolderPanel folder={current} onRename={() => setDialog({ kind: 'rename', folder: current })} onRemove={() => setDialog({ kind: 'remove', folder: current })} />
        </PanelContent>
      ) : null}
      {dialog?.kind === 'remove' ? <RemoveWithUses folder={dialog.folder} onClose={() => setDialog(null)} onRemoved={dialog.folder.id === selected ? clear : undefined} /> : null}
    </Page>
  );
}

/** The remove dialog reads what points at the folder first, so it can say so before the server refuses. */
function RemoveWithUses({ folder, onClose, onRemoved }: { folder: FolderRow; onClose: () => void; onRemoved?: () => void }) {
  const uses = useFolderUses(folder);
  return <RemoveFolderDialog folder={folder} uses={uses} onClose={onClose} onRemoved={onRemoved} />;
}
