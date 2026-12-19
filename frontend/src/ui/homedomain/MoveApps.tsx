/**
 * @file MoveApps.tsx
 * @description The last station's action: "Move apps now" asks first (each app restarts once, everyone signs in again), then starts the one job that rewrites the suite apps to the domain's names and shows its progress. The status is read again once the job ends, so the station turns green by the server's word. Owner only.
 * Used by: Stations.
 */
import { useState } from 'react';
import { applyHomeApps, isFinished, requestErrorMessage, type HomeAppPending } from '@/api';
import { Loader2 } from '@/icons/chrome';
import { useJob } from '@/lib/useJob';
import { useAuthStore } from '@/stores/authStore';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { CORAL_BUTTON } from '@/ui/controls';

export function MoveApps({ pending }: { pending: readonly HomeAppPending[] }) {
  const isOwner = useAuthStore((s) => s.me?.owner === true);
  const [jobId, setJobId] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const [handled, setHandled] = useState<string | null>(null);
  const { job } = useJob(jobId);
  const running = jobId !== null && !(job && isFinished(job));
  if (jobId && job && isFinished(job) && handled !== jobId) {
    setHandled(jobId);
    void useHomeDomainStore.getState().refresh();
  }
  const names = pending.map((a) => a.name).join(', ');
  if (!isOwner) return <p className="text-[12.5px] text-[var(--ink-2)]">Only the owner can move the apps.</p>;
  return (
    <>
      {running ? (
        <p role="status" className="flex items-center gap-2 text-[12.5px] text-[var(--ink-2)]">
          <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
          {job?.message || 'Starting…'} {job ? `${Math.round(job.progress)}%` : ''}
        </p>
      ) : (
        <div>
          <button type="button" onClick={() => setAsking(true)} className={CORAL_BUTTON}>
            Move apps now
          </button>
        </div>
      )}
      {job?.status === 'failed' ? (
        <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
          The move stopped: {job.error}
        </p>
      ) : null}
      {asking ? (
        <ConfirmDialog
          title="Move the apps to the new names?"
          actionLabel="Move apps now"
          keepOpen={false}
          onConfirm={async () => {
            try {
              setJobId(await applyHomeApps());
              return null;
            } catch (reason) {
              return requestErrorMessage(reason, 'Yard could not start the move.');
            }
          }}
          onClose={() => setAsking(false)}
        >
          <p className="text-[13.5px] text-[var(--ink)]">{names} restart once (about a minute each). Everyone signs in once more on the new names; installed web apps and passkeys made on .local are made again.</p>
        </ConfirmDialog>
      ) : null}
    </>
  );
}
