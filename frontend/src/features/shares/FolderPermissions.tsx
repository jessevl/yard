/**
 * @file FolderPermissions.tsx
 * @description The editor's note for a share whose folder belongs to someone else, so people with "Read and write" could not save into it: what is wrong in words, and one explicit button, "Make it writable for the share", that gives the whole folder to the share account as a background job. Nothing is changed before the second click.
 * Used by: ShareEditor (only when the server reports `permissions: needsFix`).
 */
import { useEffect, useState } from 'react';
import { makeShareWritable, requestErrorMessage, type Share } from '@/api';
import { useJob } from '@/lib/useJob';
import { useSharesStore } from '@/stores/sharesStore';
import { PanelSection } from '@/ui/Property';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';

export function FolderPermissions({ share }: { share: Share }) {
  const [asking, setAsking] = useState(false);
  const [jobId, setJobId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const { job } = useJob(jobId);
  const running = jobId !== null && (!job || job.status === 'queued' || job.status === 'running');
  const failed = job && (job.status === 'failed' || job.status === 'cancelled');

  const succeeded = job?.status === 'succeeded';
  useEffect(() => {
    if (succeeded) void useSharesStore.getState().load();
  }, [succeeded]);

  const start = async () => {
    setError(null);
    try {
      setJobId((await makeShareWritable(share.id)).jobId);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not start this.'));
    }
  };

  return (
    <PanelSection title="Folder permissions">
      <p className="text-[13px] text-[var(--ink)]">
        The files in {share.folderPath} belong to someone else on this server, so people with Read and write may be refused when they save. Yard has not changed them.
      </p>
      {running ? (
        <p role="status" className="text-[13px] text-[var(--ink-2)]">
          Making the folder writable… {job?.message ?? ''}
        </p>
      ) : asking ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[13px] text-[var(--ink-2)]">
            This gives every file and folder inside {share.folderPath} to the share account, and lets its group write. Apps that use these files keep reading them. It cannot be undone from here.
          </span>
          <button type="button" onClick={() => void start()} className={CORAL_BUTTON}>
            Yes, make it writable
          </button>
          <button type="button" onClick={() => setAsking(false)} className={OUTLINE_BUTTON}>
            Cancel
          </button>
        </div>
      ) : (
        <div>
          <button type="button" onClick={() => setAsking(true)} className={OUTLINE_BUTTON}>
            Make it writable for the share
          </button>
        </div>
      )}
      <ErrorLine message={error ?? (failed ? (job?.error ?? 'It did not finish.') : null)} />
    </PanelSection>
  );
}
