/**
 * @file DeleteJobDialog.tsx
 * @description Deleting a backup (its "…" menu): the person types the backup's name; the dialog says that Yard stops running it and that the restore points already stored on its destinations stay where they are (and can still be restored from the Restore page).
 * Used by: the Backups page rows and the backup's side panel.
 */
import type { BackupJob } from '@/api';
import { restorePointsOf } from '@/lib/backupText';
import { useBackupsStore } from '@/stores/backupsStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';

export function DeleteJobDialog({ job, onClose, onDeleted }: { job: BackupJob; onClose: () => void; onDeleted?: () => void }) {
  const points = restorePointsOf(job);
  return (
    <ConfirmDialog
      title={`Delete ${job.name}?`}
      word={job.name}
      actionLabel="Delete backup"
      onConfirm={async () => {
        const problem = await useBackupsStore.getState().removeJob(job.id);
        if (!problem) onDeleted?.();
        return problem;
      }}
      onClose={onClose}
    >
      <p className="text-[13.5px] text-[var(--ink)]">
        Yard stops backing up what {job.name} covers, so it is no longer protected unless another backup covers it. The {points} {points === 1 ? 'restore point' : 'restore points'} already stored on its destinations stay where they are and can still be restored from. Nothing on this server is deleted.
      </p>
    </ConfirmDialog>
  );
}
