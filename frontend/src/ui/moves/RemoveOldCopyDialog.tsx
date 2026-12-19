/**
 * @file RemoveOldCopyDialog.tsx
 * @description "Remove the old copy?": a typed confirmation of the folder's name, which asks Yard for the confirmation token and then removes the move's own source paths. The button stays off until the typed name matches; the token is asked for only when it is pressed, so nothing is deleted by a stray click. The removal runs in the background: the move shows "Removing" and then what was freed.
 * Used by: the move panel on Storage.
 */
import { confirmRemoveSource, removeSource, requestErrorMessage, type Move } from '@/api';
import { formatBytes } from '@/lib/format';
import { moveDiskName, moveWhat } from '@/lib/moveText';
import { useMovesStore } from '@/stores/movesStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';

export function RemoveOldCopyDialog({ move, onClose }: { move: Move; onClose: () => void }) {
  const name = move.plan?.confirmName ?? '';
  const freed = move.plan?.totalBytes ?? 0;
  const files = move.report?.copiedFiles || move.plan?.files || 0;
  const app = move.plan?.appStops[0] ?? move.app;
  const now = move.kind === 'app-files' ? `${app} now uses its files on` : move.kind === 'app-state' ? `${app} now keeps its app data on` : `${moveWhat(move)} now lives on`;
  const checked = move.report?.verified ? `all ${files.toLocaleString('en-GB')} files were checked` : 'the files were copied';
  return (
    <ConfirmDialog
      title="Remove the old copy?"
      actionLabel={freed > 0 ? `Remove ${formatBytes(freed)}` : 'Remove the old copy'}
      busyLabel="Removing…"
      word={name}
      onClose={onClose}
      onConfirm={async (typed) => {
        try {
          const { token } = await confirmRemoveSource(move.id, typed);
          useMovesStore.getState().apply(await removeSource(move.id, token));
          return null;
        } catch (reason) {
          return requestErrorMessage(reason, 'Yard could not remove the old copy.');
        }
      }}
    >
      <p>
        {now} {moveDiskName(move, move.destDisk)}; {checked}. This deletes the {freed > 0 ? formatBytes(freed) : 'files'} left on {moveDiskName(move, move.sourceDisk)}. It cannot be undone.
      </p>
    </ConfirmDialog>
  );
}
