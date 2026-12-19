/**
 * @file RemoveAppDialog.tsx
 * @description Remove an app (docs/api/apps.md DELETE): two choices, named by what they lose. "Keep the data" removes the containers and Yard's files and leaves folders and volumes. "Delete the data too" also removes the app's volumes and its directory, and needs the app's slug typed before the button works (AGENTS.md: nothing destructive without a typed confirmation naming what is lost). Folders elsewhere on the machine are never deleted, and the dialog says so. After the request the job's progress shows here, and success returns to the Apps list.
 * Used by: AppDetailPage.
 */
import { useEffect, useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import { removeApp, requestErrorMessage, type Mount } from '@/api';
import { useJob } from '@/lib/useJob';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { keptWhere } from './appText';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { JobSummary } from './JobSummary';

export function RemoveAppDialog({ slug, name, linked, mounts = [], onClose }: { slug: string; name: string; linked: boolean; mounts?: readonly Mount[]; onClose: () => void }) {
  const router = useRouter();
  const [deleteData, setDeleteData] = useState(false);
  const disks = useCatalogueStore((s) => s.disks);
  useEffect(() => {
    void useCatalogueStore.getState().loadDisks();
  }, []);
  // What the person asked for stays what the finished sheet says, even after the app is gone.
  const [seen] = useState(mounts);
  const kept = keptWhere(seen, disks);
  const [jobId, setJobId] = useState<string | null>(null);
  const { job } = useJob(jobId);
  const finished = job?.status === 'succeeded';
  const failed = job?.status === 'failed' || job?.status === 'cancelled';

  const remove = async (typed: string): Promise<string | null> => {
    try {
      const started = await removeApp(slug, { deleteData, confirm: deleteData ? typed : '' });
      setJobId(started.job.id);
      return null;
    } catch (e) {
      return requestErrorMessage(e, 'Yard could not remove this app.');
    }
  };

  if (jobId) {
    return (
      <Dialog
        title={`Remove ${name}`}
        onClose={onClose}
        footer={
          finished ? (
            <button type='button' className={OUTLINE_BUTTON} data-autofocus onClick={() => router.history.push('/apps')}>
              Back to Apps
            </button>
          ) : (
            <button type='button' className={OUTLINE_BUTTON} onClick={onClose} disabled={!failed && !finished}>
              Close
            </button>
          )
        }
      >
        <div className='flex flex-col gap-3 pb-2 pt-1'>
          <JobSummary job={job} doing={`Removing ${name}`} done={`${name} is removed. ${deleteData ? `Its data was deleted.${linked ? ' Its Files folder is somewhere you chose, so it stays.' : ''}` : `Its Files and App data are still ${kept}.`}`} />
        </div>
      </Dialog>
    );
  }

  return (
    <ConfirmDialog title={`Remove ${name}`} actionLabel={deleteData ? 'Delete the app and its data' : 'Remove the app'} word={deleteData ? slug : undefined} keepOpen onConfirm={remove} onClose={onClose}>
      <fieldset className='flex flex-col gap-2'>
        <legend className='sr-only'>What to remove</legend>
        <label className='flex items-start gap-2.5 rounded-[var(--radius-tree)] border border-[var(--line)] p-3'>
          <input type='radio' name='remove-mode' checked={!deleteData} onChange={() => setDeleteData(false)} className='mt-1' />
          <span>
            <b className='block font-semibold'>Keep its Files and App data</b>
            <span className='text-[12.5px] text-[var(--ink-2)]'>{`Stops ${name} and takes it off Yard’s list. Its Files and App data stay where they are, so adding it again picks up where you left off.`}</span>
          </span>
        </label>
        <label className='flex items-start gap-2.5 rounded-[var(--radius-tree)] border border-[var(--line)] p-3'>
          <input type='radio' name='remove-mode' checked={deleteData} onChange={() => setDeleteData(true)} className='mt-1' />
          <span>
            <b className='block font-semibold'>Also delete its data</b>
            <span className='text-[12.5px] text-[var(--ink-2)]'>
              {linked ? 'Also deletes its App data. Its Files folder is somewhere you chose, so it stays.' : 'Also deletes its App data and its own folder, with everything in it.'} Other folders on this machine are never deleted. You type the app’s name to confirm, and this cannot be undone.
            </span>
          </span>
        </label>
      </fieldset>
    </ConfirmDialog>
  );
}
