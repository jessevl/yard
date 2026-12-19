/**
 * @file MediaProgress.tsx
 * @description "Setting up N apps": one row per app job, each following its own job (a spinner and what it is doing, then Ready, or Failed with the error). The person may close it; setup carries on and the Pre-built page shows the same list. When the last job ends the catalogue is read again.
 * Used by: MediaGroup.
 */
import { useEffect } from 'react';
import type { MediaSetupStarted } from '@/api';
import { MediaMark } from '@/icons/MediaMark';
import { stripStamp, useJob } from '@/lib/useJob';
import { mediaName, setupStatus } from '@/lib/mediaText';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { StatusChip } from '@/ui/StatusChip';
import { useCatalogueStore } from '@/stores/prebuiltStore';

function Row({ icon, name, jobId }: { icon: React.ReactNode; name: string; jobId: string }) {
  const { job } = useJob(jobId);
  const status = setupStatus(job && job.message ? { ...job, message: stripStamp(job.message) } : job);
  return (
    <li className="flex flex-col gap-1 border-t border-[var(--line)] py-2 first:border-t-0" data-testid={`setup-row-${name}`}>
      <div className="flex items-center gap-3">
        {icon}
        <span className="min-w-0 flex-1 text-[13.5px] text-[var(--ink)]">{name}</span>
        <StatusChip status={status} />
      </div>
      {job?.status === 'failed' && job.error ? (
        <p className="pl-10 text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
          {job.error}
        </p>
      ) : null}
    </li>
  );
}

export function MediaProgress({ started, onClose }: { started: MediaSetupStarted; onClose: () => void }) {
  const last = started.jobs[started.jobs.length - 1];
  const { job: final } = useJob(last?.jobId ?? null);
  const over = final?.status === 'succeeded' || final?.status === 'failed' || final?.status === 'cancelled';
  useEffect(() => {
    if (over) void useCatalogueStore.getState().load();
  }, [over]);
  const n = started.jobs.length;
  return (
    <Dialog
      title={`Setting up ${n} ${n === 1 ? 'app' : 'apps'}`}
      onClose={onClose}
      footer={
        <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
          Close
        </button>
      }
    >
      <ul aria-label="Setup progress" className="flex flex-col">
        {started.jobs.map((j) => (
          <Row key={j.jobId} icon={<MediaMark id={j.app} size={28} />} name={mediaName(j.app)} jobId={j.jobId} />
        ))}
      </ul>
      <p className="pt-2 text-[12.5px] text-[var(--ink-2)]">You can close this; setup carries on and the apps in the list turn to Running as they finish.</p>
    </Dialog>
  );
}
