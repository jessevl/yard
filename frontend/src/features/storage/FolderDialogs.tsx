/**
 * @file FolderDialogs.tsx
 * @description The dialogs of the Folders screen: make a folder (name, disk, path on that disk) or rename one, and remove one. Removing only forgets the folder; its files stay on the disk, and the dialog says so. The dialog names what still points at the folder, and the server's refusal for a share or backup that uses it is shown as it came.
 * Used by: the Folders screen.
 */
import { useState } from 'react';
import { requestErrorMessage, type Disk, type Folder } from '@/api';
import { useFoldersStore } from '@/stores/foldersStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { Dialog } from '@/ui/Dialog';
import { SelectField, TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import type { FolderUses } from './useFolderUses';

export function FolderDialog({ disks, folder, onClose }: { disks: readonly Disk[]; folder?: Folder; onClose: () => void }) {
  const { create, rename } = useFoldersStore();
  const first = disks[0];
  const [name, setName] = useState(folder?.name ?? '');
  const [disk, setDisk] = useState(folder?.disk ?? first?.id ?? '');
  const [path, setPath] = useState(folder?.path ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const chosen = disks.find((d) => d.id === disk);
  const system = chosen?.role === 'system';

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      if (folder) await rename(folder.id, name);
      else await create({ name, disk, path });
      onClose();
    } catch (e) {
      setError(requestErrorMessage(e, folder ? 'Yard could not rename the folder.' : 'Yard could not make the folder.'));
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={folder ? `Rename ${folder.name}` : 'New folder'}
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={busy || !name.trim() || (!folder && !path.trim())} onClick={() => void save()}>
            {folder ? 'Rename' : 'Make folder'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3.5">
        <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} help="What shares, apps and backups call it." autoComplete="off" data-autofocus />
        {folder ? (
          <p className="text-[12.5px] text-[var(--ink-2)]">
            Lives at <span className="font-mono">{folder.abs}</span>. Moving a folder to another place is not done here.
          </p>
        ) : (
          <>
            <SelectField label="Disk" value={disk} onChange={(e) => setDisk(e.target.value)}>
              {disks.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                </option>
              ))}
            </SelectField>
            <TextField
              label="Path on the disk"
              value={path}
              onChange={(e) => setPath(e.target.value)}
              placeholder={system ? 'srv/data' : 'Media'}
              help={`Made at ${chosen?.mount === '/' ? '' : (chosen?.mount ?? '')}/${path || '…'}${system ? '. On the system disk, folders live under srv/.' : ''}`}
              autoComplete="off"
              spellCheck={false}
            />
          </>
        )}
        <ErrorLine message={error} />
      </div>
    </Dialog>
  );
}

export function RemoveFolderDialog({ folder, uses, onClose, onRemoved }: { folder: Folder; uses?: FolderUses | null; onClose: () => void; onRemoved?: () => void }) {
  const remove = useFoldersStore((s) => s.remove);
  const shares = uses?.shares.map((s) => s.name) ?? [];
  const jobs = uses?.jobs.map((j) => j.name) ?? [];
  const pointing = [folder.apps.length ? `apps ${folder.apps.join(', ')}` : '', shares.length ? `shares ${shares.join(', ')}` : '', jobs.length ? `backup jobs ${jobs.join(', ')}` : ''].filter(Boolean);
  return (
    <ConfirmDialog
      title={`Remove ${folder.name}`}
      actionLabel="Remove folder"
      onConfirm={async () => {
        try {
          await remove(folder.id);
          onRemoved?.();
          return null;
        } catch (e) {
          return requestErrorMessage(e, 'Yard could not remove the folder.');
        }
      }}
      onClose={onClose}
    >
      <div className="flex flex-col gap-2">
        <p>
          Yard forgets the folder <b>{folder.name}</b>. Its files stay where they are, in <span className="font-mono">{folder.abs}</span>; nothing is deleted.
        </p>
        {pointing.length ? <p>Still pointing at it: {pointing.join('; ')}. Yard refuses while a share or backup job uses it; change those first.</p> : null}
      </div>
    </ConfirmDialog>
  );
}
