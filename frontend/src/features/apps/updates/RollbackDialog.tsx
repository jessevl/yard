/**
 * @file RollbackDialog.tsx
 * @description Manual rollback from History: says before anything happens what will change (the containers are recreated from the images the chosen run started from, listed per service), what happens to the data (it stays as it is or, when the update made a backup and the person chooses it, goes back to that backup), and that a failed rollback puts the app back as it was. After the person confirms, the job's progress and its plain outcome show in the dialog.
 * Used by: HistoryTab.
 */
import { useEffect, useRef, useState } from 'react';
import { isFinished, type HistoryRun } from '@/api';
import { formatDateTime } from '@/lib/format';
import { useJob } from '@/lib/useJob';
import { useUpdatesStore } from '@/stores/updatesStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { JobSummary } from '../JobSummary';
import { imageLines } from './updateText';

export function RollbackDialog({ slug, name, run, onClose }: { slug: string; name: string; run: HistoryRun; onClose: () => void }) {
  const current = useUpdatesStore((s) => s.runs[slug]);
  const started = current?.kind === 'rollback' ? current : undefined;
  const { job } = useJob(started?.jobId ?? null);
  const finished = job ? isFinished(job) : false;
  const handled = useRef<string | null>(null);
  const jobId = started?.jobId ?? null;

  useEffect(() => {
    if (!jobId || !finished || handled.current === jobId) return;
    handled.current = jobId;
    void useUpdatesStore.getState().finishRun(slug);
  }, [jobId, finished, slug]);

  const hasBackup = run.restorePoint !== '';
  const [restoreData, setRestoreData] = useState(true);
  const pending = Boolean(started && !started.error && !finished);
  const lines = imageLines(run.from);

  const footer = started && !started.error ? (
    <button
      type="button"
      className={OUTLINE_BUTTON}
      data-autofocus
      disabled={pending}
      onClick={() => {
        useUpdatesStore.getState().clearRun(slug);
        onClose();
      }}
    >
      Close
    </button>
  ) : (
    <>
      <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
        Cancel
      </button>
      <button type="button" className="inline-flex h-8 flex-shrink-0 items-center justify-center rounded-full border px-3.5 text-[13px] font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-not-allowed disabled:opacity-60" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)', borderColor: 'var(--hue-orange-stroke)' }} onClick={() => void useUpdatesStore.getState().rollback(slug, run.id, hasBackup && restoreData)}>
        Roll back {name}
      </button>
    </>
  );

  return (
    <Dialog title={`Roll back ${name}`} onClose={onClose} footer={footer}>
      {started && !started.error ? (
        <div className="flex flex-col gap-3 pb-2 pt-1">
          <JobSummary job={job} doing={`Rolling back ${name}`} />
          {finished && job?.status === 'succeeded' ? <p className="text-[13px] text-[var(--ink-2)]">{name} runs the images from {formatDateTime(run.created)} again.</p> : null}
        </div>
      ) : (
        <div className="flex flex-col gap-3 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
          <p>
            Yard will recreate {name}’s containers from the images it ran before the {run.kind} of {formatDateTime(run.created)}:
          </p>
          <ul className="flex flex-col gap-1 rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-3 py-2" aria-label="Images that will run">
            {lines.map((l) => (
              <li key={l.service} className="flex flex-wrap items-baseline gap-2 text-[12.5px]">
                <span className="font-mono font-medium">{l.service}</span>
                <span className="font-mono text-[var(--ink-2)]">
                  {l.tag || 'pinned image'}
                  {l.digest ? ` · ${l.digest}` : ''}
                </span>
              </li>
            ))}
          </ul>
          {hasBackup ? (
            <>
              <p className="text-[var(--ink)]">
                Yard made a backup of {name} before this {run.kind}. The older images often cannot read what the newer version wrote to its database.
              </p>
              <label className="flex items-start gap-2 rounded-2xl border border-[var(--line)] px-3 py-2 text-[13px]">
                <input type="checkbox" className="mt-0.5" checked={restoreData} onChange={(e) => setRestoreData(e.target.checked)} />
                <span>
                  <b className="font-semibold">Also restore the data from before the {run.kind}.</b> The database and the app’s files go back to that backup. Anything saved in {name} since is lost.
                </span>
              </label>
            </>
          ) : (
            <p className="text-[var(--ink)]">
              <b className="font-semibold">Images only.</b> No backup was made before this {run.kind}, so the app’s data, folders and databases stay exactly as they are now. An app whose database a newer version has changed may not start with the older images.
            </p>
          )}
          <p className="text-[12.5px] text-[var(--ink-2)]">The app restarts, which takes it offline for a moment. If the rollback fails, Yard puts the app back as it is now.</p>
          <ErrorLine message={started?.error ?? null} />
        </div>
      )}
    </Dialog>
  );
}
