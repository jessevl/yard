/**
 * @file DeployProgress.tsx
 * @description A job's progress: the app being built in place as a picture, the step in words, a progress bar, the job's log streamed as it is written, and how it ended. A failed deploy shows compose's own message and, when compose named a line, the file with that line marked so the person can fix it and deploy again; the files Yard wrote stay in place. Cancel is offered while it runs.
 * Used by: the New app page and the Compose tab.
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { cancelJob, requestErrorMessage } from '@/api';
import { Check, ExternalLink, Loader2, AlertTriangle } from '@/icons/chrome';
import { BuildPicture } from '@/pictures/build';
import { colourKeyOf } from '@/pictures/kit/palette';
import { errorLine, errorText, type Mark } from '@/lib/composeDraft';
import { plainLog, useJob } from '@/lib/useJob';
import { useAppsStore } from '@/stores/appsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { openAddress } from '../updates/routeText';
import { Card, CardHeader } from '@/ui/Card';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { PortsInUseLink } from './FoundPanel';
import { LazyComposeEditor } from './LazyComposeEditor';

interface DeployProgressProps {
  jobId: string;
  /** The compose text that was sent; shown with the failing line marked. */
  compose: string;
  /** What is being done, for the heading ("Deploying Drift"). */
  title: string;
  /** The job succeeded and the person chose to continue. */
  onOpen: () => void;
  /** The app being deployed: when it is done, "Open the app" opens the app itself (new tab) and onOpen becomes "See it in Yard". */
  slug?: string;
  /** The job failed and the person chose to go back to the file. */
  onBack: () => void;
}

const STEPS = ['Downloading', 'Starting', 'Checking it answers', 'Ready'] as const;

/** Which of the four steps the job is on, from its progress: the server reports 5 (pulling), 55 (starting and waiting), 95 (finishing). */
function stepOf(status: string, progress: number): number {
  if (status === 'succeeded') return STEPS.length;
  if (progress >= 95) return 2;
  if (progress >= 55) return 1;
  return 0;
}

function Steps({ status, progress }: { status: string; progress: number }) {
  const at = stepOf(status, progress);
  const failed = status === 'failed' || status === 'cancelled';
  return (
    <ol className="flex flex-col gap-1.5" aria-label="Steps" data-testid="deploy-steps">
      {STEPS.map((label, i) => {
        const done = i < at;
        const current = i === at && !failed;
        return (
          <li key={label} className="flex items-center gap-2.5 text-[13.5px]" aria-current={current ? 'step' : undefined} style={{ color: done || current ? 'var(--ink)' : 'var(--ink-2)' }}>
            {done ? <Check className="h-4 w-4" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} /> : current ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : <span className="h-4 w-4 rounded-full border border-[var(--line)]" aria-hidden="true" />}
            <span className={current ? 'font-medium' : ''}>{label}</span>
            <span className="sr-only">{done ? ' (done)' : current ? ' (now)' : ' (waiting)'}</span>
          </li>
        );
      })}
    </ol>
  );
}

export function DeployProgress({ jobId, compose, title, onOpen, slug, onBack }: DeployProgressProps) {
  const { job, lines } = useJob(jobId, { log: true });
  const [cancelError, setCancelError] = useState<string | null>(null);
  const log = useRef<HTMLPreElement>(null);
  const mobile = useIsMobile();
  // The container is built in the app's colour: Drift's coral when the file runs its image, else orange (no icon is known yet).
  const colour = useMemo(() => colourKeyOf({ slug: '', image: compose, icon: { hue: 'orange' } }), [compose]);

  // Follow the end of the log as lines arrive.
  useEffect(() => {
    const el = log.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [lines.length]);

  const status = job?.status ?? 'queued';
  const done = status === 'succeeded';
  // The app's routes and published ports are only complete once the deploy has finished: read them then.
  useEffect(() => {
    if (!done || !slug) return;
    void useAppsStore.getState().loadApp(slug);
    void useUpdatesStore.getState().loadRoutes();
  }, [done, slug]);
  const app = useAppsStore((s) => (slug ? s.detail[slug] : undefined));
  const routes = useUpdatesStore((s) => (slug ? s.routes?.[slug] : undefined));
  const names = useUpdatesStore((s) => s.names);
  const address = app ? openAddress(app, routes, names) : null;
  const running = status === 'queued' || status === 'running';
  const failed = status === 'failed' || status === 'cancelled';
  const line = failed && job ? errorLine(job.error) : null;
  const marks: Mark[] = line && job ? [{ line, severity: 'error', message: errorText(job.error) }] : [];

  const reveal = useMemo(() => (line ? { line } : null), [line]);

  const cancel = async () => {
    try {
      await cancelJob(jobId);
    } catch (error) {
      setCancelError(requestErrorMessage(error, 'Yard could not cancel this.'));
    }
  };

  return (
    <Card label={title} className="gap-4">
      <CardHeader title={title} meta={status === 'succeeded' ? 'Ready' : job?.message || (status === 'queued' ? 'Waiting for another job on this app' : '')} />
      <BuildPicture job={job} colour={colour} className={`w-full overflow-hidden rounded-[var(--radius-card)] ${mobile ? 'h-[140px]' : 'h-[170px]'}`} />
      <div className="flex items-center gap-2.5 text-[13.5px]" role="status" aria-live="polite" data-testid="deploy-status">
        {running ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
        {status === 'succeeded' ? <Check className="h-4 w-4" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} /> : null}
        {failed ? <AlertTriangle className="h-4 w-4" aria-hidden="true" style={{ color: 'var(--hue-red-ink)' }} /> : null}
        <span className="font-medium text-[var(--ink)]">{running ? (status === 'queued' ? 'Queued' : 'Working') : status === 'succeeded' ? 'Done' : status === 'cancelled' ? 'Cancelled' : 'Failed'}</span>
        {job && running ? <span className="text-[var(--ink-2)]">{Math.round(job.progress)}%</span> : null}
      </div>
      <div role="progressbar" aria-label={title} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(status === 'succeeded' ? 100 : (job?.progress ?? 0))} className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--paper-3)]">
        <i className="block h-full rounded-full bg-[var(--ink-2)] motion-safe:transition-[width] motion-safe:duration-300" style={{ width: `${status === 'succeeded' ? 100 : (job?.progress ?? 0)}%` }} />
      </div>

      <Steps status={status} progress={job?.progress ?? 0} />

      {failed && job ? <ErrorLine message={job.error ? errorText(job.error) : 'The job did not finish.'} /> : null}
      {failed && job && /Port \d+ is in use/.test(job.error ?? '') ? (
        <p className="text-[12.5px] text-[var(--ink-2)]">
          <PortsInUseLink /> shows which app or process holds each port.
        </p>
      ) : null}
      <ErrorLine message={cancelError} />

      <details open={failed} className="rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-2.5">
        <summary className="cursor-pointer text-[13px] font-medium text-[var(--ink)]">Show details</summary>
        <div className="mt-2">
          <pre
            ref={log}
            tabIndex={0}
            aria-label="Job log"
            className="max-h-[320px] min-h-[120px] overflow-auto whitespace-pre-wrap break-words rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-3.5 py-2.5 font-mono text-xs leading-5 text-[var(--ink-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
            data-testid="job-log"
          >
            {lines.length === 0 ? 'Waiting for the first line…' : plainLog(lines).join('\n')}
          </pre>
        </div>
      </details>

      {failed && line ? (
        <div className="flex flex-col gap-2">
          <p className="text-[13px] text-[var(--ink)]">Compose stopped at line {line} of compose.yml.</p>
          <LazyComposeEditor value={compose} readOnly marks={marks} revealLine={reveal} label="compose.yml with the failing line marked" />
        </div>
      ) : null}

      <div className="flex flex-wrap justify-end gap-2">
        {running ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={() => void cancel()}>
            Cancel
          </button>
        ) : null}
        {failed ? (
          <button type="button" className={CORAL_BUTTON} onClick={onBack}>
            Back to the file
          </button>
        ) : null}
        {status === 'succeeded' ? (
          address ? (
            <>
              <button type="button" className={OUTLINE_BUTTON} onClick={onOpen}>
                See it in Yard
              </button>
              <a href={address} target="_blank" rel="noopener" className={CORAL_BUTTON}>
                Open the app
                <ExternalLink className="h-4 w-4" aria-hidden="true" />
              </a>
            </>
          ) : (
            <button type="button" className={CORAL_BUTTON} onClick={onOpen}>
              {slug ? 'See it in Yard' : 'Open the app'}
            </button>
          )
        ) : null}
      </div>
    </Card>
  );
}
