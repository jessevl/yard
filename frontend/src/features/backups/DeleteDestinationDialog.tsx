/**
 * @file DeleteDestinationDialog.tsx
 * @description Removing a destination: the person types its name; the dialog says Yard only forgets it, the backups already stored there stay where they are, and which backups lose a place to write to.
 * Used by: the destination cards, the destinations table and the destination's side panel.
 */
import type { BackupJob, Destination } from '@/api';
import { useBackupsStore } from '@/stores/backupsStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';

export function DeleteDestinationDialog({ destination: d, jobs, onClose, onDeleted }: { destination: Destination; jobs: readonly BackupJob[]; onClose: () => void; onDeleted?: () => void }) {
  const using = jobs.filter((job) => job.destinations.includes(d.id));
  return (
    <ConfirmDialog
      title={`Remove ${d.name}?`}
      word={d.name}
      actionLabel="Remove destination"
      onConfirm={async () => {
        const problem = await useBackupsStore.getState().removeDestination(d.id);
        if (!problem) onDeleted?.();
        return problem;
      }}
      onClose={onClose}
    >
      <p className="text-[13.5px] text-[var(--ink)]">Yard forgets this destination. The backups already stored there stay where they are; Yard just stops writing to it and cannot restore from it until it is added again.</p>
      {using.length > 0 ? <p className="mt-2 text-[13.5px] text-[var(--ink)]">{using.map((j) => j.name).join(', ')} {using.length === 1 ? 'writes' : 'write'} here and would lose this place to keep backups.</p> : null}
    </ConfirmDialog>
  );
}
