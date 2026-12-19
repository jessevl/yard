/**
 * @file InstallRsync.tsx
 * @description "Install rsync": shown by a plan that says the host has no rsync. It starts the install job (apt-get through Yard, audited), follows it, and calls `onInstalled` when it succeeds so the plan sheet can plan again and the move can go on. A failed install says why and can be tried again.
 * Used by: the plan sheet and the wizard's Bring data in step.
 */
import { useState } from 'react';
import { installRsync, requestErrorMessage } from '@/api';
import { Loader2 } from '@/icons/chrome';
import { useJob } from '@/lib/useJob';
import { OUTLINE_BUTTON } from '@/ui/controls';

export function InstallRsync({ onInstalled }: { onInstalled: () => void }) {
  const [jobId, setJobId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [handled, setHandled] = useState<string | null>(null);
  const { job } = useJob(jobId);
  const finished = job?.status === 'succeeded' || job?.status === 'failed' || job?.status === 'cancelled';
  const running = jobId !== null && !finished;

  // The effect-free way to react once to a job ending: remember which job was already handled.
  if (job?.status === 'succeeded' && jobId && handled !== jobId) {
    setHandled(jobId);
    onInstalled();
  }

  const start = async () => {
    setError(null);
    try {
      setJobId((await installRsync()).jobId);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not start the install.'));
    }
  };

  return (
    <div className="flex flex-col gap-1.5">
      <div>
        <button type="button" className={OUTLINE_BUTTON} disabled={running} onClick={() => void start()}>
          {running ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
          {running ? 'Installing rsync…' : 'Install rsync'}
        </button>
      </div>
      {job?.status === 'failed' ? <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>The install failed: {job.error}</p> : null}
      {error ? <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>{error}</p> : null}
    </div>
  );
}
