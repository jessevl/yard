/**
 * @file MovePartDialog.tsx
 * @description "Move" on a part of a disk: asks where to. The choices are a Files disk other than the current one, with its free space, and, for a folder, an existing folder (its files are then copied into that folder). It plans nothing itself: "Plan the move" opens the plan sheet with the request, where the space check and the problems are shown.
 * Used by: PartPanel.
 */
import { useEffect, useState } from 'react';
import { type MapDisk, type MapPart, type MoveRequest } from '@/api';
import { formatBytes } from '@/lib/format';
import { appFilesRequest, diskFree, filesTargets, folderRequest, intoFolderRequest } from '@/lib/moveRequests';
import { useDisksStore } from '@/stores/disksStore';
import { useFoldersStore } from '@/stores/foldersStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { SelectField } from '@/ui/fields';
import { MovePlanDialog } from '@/ui/moves/MovePlanDialog';
import { ErrorLine } from '@/ui/Page';

export function MovePartDialog({ part, disk, onClose }: { part: MapPart; disk: MapDisk; onClose: () => void }) {
  const list = useDisksStore((s) => s.list);
  const allFolders = useFoldersStore((s) => s.folders);
  const disks = list?.disks ?? [];
  const folders = allFolders ?? [];
  const targets = filesTargets(disks, disk.serial);
  const intoFolders = part.kind === 'app' ? [] : folders.filter((f) => f.id !== part.ref && f.available);
  useEffect(() => {
    if (!useFoldersStore.getState().folders) void useFoldersStore.getState().load();
  }, []);
  const [choice, setChoice] = useState('');
  const [request, setRequest] = useState<MoveRequest | null>(null);
  const [error, setError] = useState<string | null>(null);

  const plan = async () => {
    setError(null);
    if (choice.startsWith('folder:')) {
      setRequest(intoFolderRequest(part.path, choice.slice('folder:'.length)));
      return;
    }
    const serial = choice.slice('disk:'.length);
    if (part.kind !== 'app') {
      setRequest(folderRequest(part.ref, serial));
      return;
    }
    // The bind row's own folder: an app without a yard.files label cannot be told apart by Yard, so the person's pick is the source.
    setRequest(appFilesRequest(part.ref, serial, [part.path]));
  };

  if (request) return <MovePlanDialog request={request} onClose={onClose} />;
  return (
    <Dialog
      title={`Move ${part.label}`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={!choice} onClick={() => void plan()}>
            Plan the move
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
        <p className="text-[13px] text-[var(--ink-2)]">
          {part.kind === 'app' ? 'The app keeps running until the last pass.' : 'Shares and backups follow a folder that moves.'} Yard shows what it would do before anything is copied.
        </p>
        {targets.length === 0 && intoFolders.length === 0 ? (
          <p className="rounded-2xl bg-[var(--paper-2)] px-3 py-2.5 text-[13px] text-[var(--ink)]">No other Files disk is ready. Set up a disk for files first.</p>
        ) : (
          <SelectField label="Where to" value={choice} onChange={(e) => setChoice(e.target.value)}>
            <option value="">Choose…</option>
            {targets.length > 0 ? (
              <optgroup label="A Files disk">
                {targets.map((d) => (
                  <option key={d.serial} value={`disk:${d.serial}`}>
                    {d.name || d.model} · {formatBytes(diskFree(d))} free
                  </option>
                ))}
              </optgroup>
            ) : null}
            {intoFolders.length > 0 ? (
              <optgroup label="An existing folder">
                {intoFolders.map((f) => (
                  <option key={f.id} value={`folder:${f.id}`}>
                    {f.name} · {f.diskName}
                  </option>
                ))}
              </optgroup>
            ) : null}
          </SelectField>
        )}
        <ErrorLine message={error} />
      </div>
    </Dialog>
  );
}
