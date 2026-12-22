/**
 * @file UpdateRunSteps.tsx
 * @description The update dialog's steps, with health checks, confirmed rollbacks and the job error at the step that failed.
 * Used by: ReviewUpdateDialog.
 */
import type { App, Job, RunResult } from '@/api';
import { AppLink } from '@frameer/shell/AppLink';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { Step, Steps } from '@frameer/components/ui/Steps';
import { containerStatus } from '@/ui/status';
import { StatusDotWord } from '@/ui/StatusDotWord';
import { updateProgress, type UpdateStepId } from './updateSteps';
import { jobOutcome, outcomeOf } from './updateText';

const CAP = 'text-[12.5px] text-[var(--ink-2)]';

interface Props {
  slug: string;
  name: string;
  /** The version the app runs now (before the update), or empty when unknown. */
  version: string;
  job: Pick<Job, 'kind' | 'status' | 'progress' | 'message' | 'error'> | undefined;
  result: RunResult | undefined;
  /** The backup destination, or null when none is set up (then there is no Back up step). */
  destination: string | null;
  app: App | undefined;
}

const TITLES: Record<UpdateStepId, { todo: string; now: string; done: string }> = {
  backup: { todo: 'Back up', now: 'Backing up', done: 'Backed up' },
  download: { todo: 'Download', now: 'Downloading', done: 'Downloaded' },
  swap: { todo: 'Swap in', now: 'Swapping in', done: 'Swapped in' },
  health: { todo: 'Check it is healthy', now: 'Checking it is healthy', done: 'Healthy' },
};

function Bar({ value, label }: { value: number; label: string }) {
  const percent = Math.max(0, Math.min(100, Math.round(value)));
  return (
    <div role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent} className="h-1.5 overflow-hidden rounded-full bg-[var(--paper-3)]">
      <i className="block h-full rounded-full bg-[var(--ink-2)] motion-safe:transition-[width] motion-safe:duration-300" style={{ width: `${percent}%` }} />
    </div>
  );
}

function Health({ app }: { app: App }) {
  if (app.containers.length === 0) return null;
  return (
    <Facts>
      {app.containers.map((c) => (
        <Fact key={c.id} label={c.service || c.name}>
          <StatusDotWord status={containerStatus(c)} />
        </Fact>
      ))}
    </Facts>
  );
}

export function UpdateRunSteps({ slug, name, version, job, result, destination, app }: Props) {
  const progress = updateProgress(job, result);
  const back = progress.ending === 'went-back';
  const failed = progress.ending === 'failed';
  const logs = (
    <AppLink href={`/logs?app=${encodeURIComponent(slug)}`} className="self-start rounded-sm text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
      Open the logs
    </AppLink>
  );
  // Without a backup destination there is no Back up step; the job's first step is the download.
  const ids = (['backup', 'download', 'swap', 'health'] as const).filter((id) => id !== 'backup' || destination);
  const state = (id: UpdateStepId) => (id === 'download' && !destination && progress.steps.backup === 'current' ? 'current' : progress.steps[id]);
  const lines: Partial<Record<UpdateStepId, string>> = {
    backup: destination ? `${destination} · a restore point to go back to` : undefined,
    download: progress.steps.download === 'current' ? `${name} keeps running` : undefined,
    swap: progress.steps.swap === 'done' ? `${name} was swapped to the new images` : `${name} stops for a moment`,
  };

  return (
    <Steps label="Update progress">
      {ids.map((id) => {
        const s = state(id);
        if (id === 'health' && s === 'current' && failed && job) {
          const rollbackFailed = result === 'rollback_failed';
          const failure = rollbackFailed ? outcomeOf(result) : jobOutcome('update', job.status, job.error);
          return (
            <Step key={id} state={s} title={<span style={{ color: 'var(--hue-red-ink)' }}>{failure.title}</span>}>
              <span role="alert" className={`${CAP} [overflow-wrap:anywhere]`}>
                {failure.detail}
                {rollbackFailed && job.error ? <span className="mt-1 block font-mono text-xs">{job.error}</span> : null}
              </span>
              {logs}
            </Step>
          );
        }
        if (id === 'health') {
          const title = back ? (progress.goingBack ? `Going back${version ? ` to ${version}` : ''}` : `Went back${version ? ` to ${version}` : ' to the old images'}`) : s === 'done' ? TITLES.health.done : s === 'current' ? TITLES.health.now : TITLES.health.todo;
          return (
            <Step key={id} state={back ? 'current' : s} title={back ? <span style={{ color: 'var(--hue-orange-ink)' }}>{title}</span> : title}>
              {back ? (
                <>
                  <span className={CAP}>{progress.goingBack ? 'The new version did not come up healthy. Yard is putting the old images back.' : 'The new version did not come up healthy, so Yard put the old images back and the app runs as before.'}</span>
                  {logs}
                </>
              ) : s === 'current' ? (
                <>
                  <Bar value={job?.progress ?? 0} label="Update progress" />
                  {app ? <Health app={app} /> : null}
                </>
              ) : s === 'done' ? (
                <span className={CAP}>Every container is healthy.</span>
              ) : (
                <span className={CAP}>Up to 5 minutes. If a container stays unhealthy, Yard tries to go back by itself.</span>
              )}
            </Step>
          );
        }
        const title = s === 'done' ? TITLES[id].done : s === 'current' ? TITLES[id].now : TITLES[id].todo;
        return (
          <Step key={id} state={s} title={title}>
            {lines[id] ? <span className={CAP}>{lines[id]}</span> : null}
            {s === 'current' && !failed ? <Bar value={job?.progress ?? 0} label={`${TITLES[id].now}`} /> : null}
            {s === 'current' && failed ? (
              <span role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
                {job?.error || 'The update did not finish. Nothing was changed.'}
              </span>
            ) : null}
          </Step>
        );
      })}
    </Steps>
  );
}
