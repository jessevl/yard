/**
 * @file AppActions.tsx
 * @description The app's actions: Start when it is stopped, otherwise Restart and Stop, plus Recreate (only for apps Yard manages: the server answers 409 for the others), Shell and the shared Remove… button (ui/RemoveButton, the same as a container's panel). Each action is a job; while it runs the buttons are off and a notice says what is happening ("Stopping Immich · …"), and a failure stays on screen with the server's reason until dismissed. The app's own topic then brings the new state.
 * Used by: App detail's side panel.
 */
import type { AppAction, App, Job } from '@/api';
import { useJob } from '@/lib/useJob';
import { Play, RefreshCw, RotateCcw, Square, Terminal } from '@/icons/chrome';
import { useJobsStore } from '@/stores/jobsStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { RemoveButton } from '@/ui/RemoveButton';
import { JobSummary } from './JobSummary';

const DOING: Record<AppAction, string> = { start: 'Starting', stop: 'Stopping', restart: 'Restarting', recreate: 'Recreating' };

/** The notice under the buttons: the running job, or the failure to dismiss. */
export function ActionNotice({ app, job }: { app: App; job: Job | undefined }) {
  const run = useJobsStore((s) => s.actions[app.slug]);
  if (!run) return null;
  const failedJob = job?.status === 'failed' || job?.status === 'cancelled';
  return (
    <div className="flex flex-col gap-1.5" data-testid="action-notice">
      {run.error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {run.error}
        </p>
      ) : (
        <JobSummary job={job} doing={`${DOING[run.action]} ${app.name}`} />
      )}
      {run.error || failedJob ? (
        <button type="button" className="self-start rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" onClick={() => useJobsStore.getState().clearAction(app.slug)}>
          Dismiss
        </button>
      ) : null}
    </div>
  );
}

interface AppActionsProps {
  app: App;
  onShell: () => void;
  onRemove: () => void;
}

export function AppActions({ app, onShell, onRemove }: AppActionsProps) {
  const run = useJobsStore((s) => s.actions[app.slug]);
  const { job } = useJob(run?.jobId ?? null);
  const busy = Boolean(run && !run.error && (!job || job.status === 'queued' || job.status === 'running'));
  const go = (action: AppAction) => void useJobsStore.getState().runAction(app.slug, action);
  const running = app.containers.some((c) => c.condition !== 'stopped');
  const shellable = app.containers.some((c) => c.state === 'running');

  return (
    <div className="flex flex-col gap-2" data-testid="app-actions">
      <div className="flex flex-wrap gap-1.5">
        {app.state === 'stopped' || !running ? (
          <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={busy} onClick={() => go('start')}>
            <Play className="h-4 w-4" aria-hidden="true" />
            Start
          </button>
        ) : (
          <>
            <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={busy} onClick={() => go('restart')}>
              <RotateCcw className="h-4 w-4" aria-hidden="true" />
              Restart
            </button>
            <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={busy} onClick={() => go('stop')}>
              <Square className="h-4 w-4" aria-hidden="true" />
              Stop
            </button>
          </>
        )}
      </div>
      <div className="flex flex-wrap gap-1.5">
        {app.managed ? (
          <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={busy} onClick={() => go('recreate')} title="Recreate the containers from the compose file">
            <RefreshCw className="h-4 w-4" aria-hidden="true" />
            Recreate
          </button>
        ) : null}
        <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={!shellable} onClick={onShell} title={shellable ? 'Open a shell in a container' : 'No container is running'}>
          <Terminal className="h-4 w-4" aria-hidden="true" />
          Shell
        </button>
        {app.managed ? <RemoveButton onRemove={onRemove} /> : null}
      </div>
      <ActionNotice app={app} job={job} />
    </div>
  );
}
