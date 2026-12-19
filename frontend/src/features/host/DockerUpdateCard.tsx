/**
 * @file DockerUpdateCard.tsx
 * @description The Docker engine update: a row with the installed version and the one waiting (old → new in mono), the sentence about everything stopping while the engine restarts and an "Update Docker…" button that asks first (every app stops), and while a run is going its eight steps with a word each. The run survives Yard restarting, so while the reads fail the card says Yard is restarting and keeps waiting; a failed run says why and which apps did not come back.
 * Used by: the Host updates page.
 */
import { useState } from 'react';
import type { DockerRun, DockerUpdateState } from '@/api';
import { AlertTriangle, Box, Check, Loader2 } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { DOCKER_STEPS, engineVersion, finishedSteps, shortVersion } from './hostUpdatesText';

function Steps({ run }: { run: DockerRun }) {
  const done = finishedSteps(run.step);
  return (
    <ol className="flex flex-col gap-1.5" aria-label="Steps" data-testid="docker-steps">
      {DOCKER_STEPS.map((step, index) => {
        const finished = run.status === 'succeeded' || index <= done;
        const current = run.status === 'running' && index === done + 1;
        return (
          <li key={step.id} className="flex items-center gap-2 text-[13px]" aria-current={current ? 'step' : undefined}>
            {finished ? <Check className="h-4 w-4 flex-shrink-0" style={{ color: 'var(--hue-green-ink)' }} aria-hidden="true" /> : current ? <Loader2 className="h-4 w-4 flex-shrink-0 animate-spin" aria-hidden="true" /> : <span className="h-4 w-4 flex-shrink-0 text-center text-[var(--ink-2)]" aria-hidden="true">·</span>}
            <span className={finished || current ? 'text-[var(--ink)]' : 'text-[var(--ink-2)]'}>{step.label}</span>
            <span className="sr-only">{finished ? ' (done)' : current ? ' (in progress)' : ' (waiting)'}</span>
          </li>
        );
      })}
    </ol>
  );
}

function Outcome({ run }: { run: DockerRun }) {
  const down = run.results.filter((r) => !r.ok).map((r) => r.slug);
  if (run.status === 'running') {
    return (
      <p role="status" className="text-[13px] text-[var(--ink)]">
        Updating Docker{run.attempts > 1 ? ` (Yard has restarted ${run.attempts - 1} ${run.attempts === 2 ? 'time' : 'times'} meanwhile)` : ''}. Apps are stopped until it is done.
      </p>
    );
  }
  if (run.status === 'failed') {
    return (
      <p role="alert" className="flex items-start gap-2 text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
        <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
        <span>
          The last Docker update failed{run.error ? `: ${run.error}` : '.'}
          {down.length > 0 ? ` These apps did not come back healthy: ${down.join(', ')}.` : ''}
        </span>
      </p>
    );
  }
  return (
    <p className="text-[13px] text-[var(--ink-2)]">
      Updated to {shortVersion(run.toVersion)} on {formatDateTime(run.finishedAt)}. {run.apps.length} {run.apps.length === 1 ? 'app' : 'apps'} checked healthy.
    </p>
  );
}

export function DockerUpdateCard({ docker, offline, blocked, onStart }: { docker: DockerUpdateState; offline: boolean; blocked: boolean; onStart: () => Promise<boolean> }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  if (!docker.installed) return null;
  const last = docker.last;
  const running = last?.status === 'running';

  const start = async () => {
    setBusy(true);
    await onStart();
    setBusy(false);
    setAsking(false);
  };

  const next = docker.pending[0]?.new;
  return (
    <section aria-label="Docker engine" className="flex flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-[18px] py-3.5">
      <div className="flex flex-wrap items-center gap-3">
        <GlyphTile size={40}>
          <Box className="h-5 w-5" />
        </GlyphTile>
        <div className="flex min-w-0 flex-[1_1_160px] flex-col gap-0.5">
          <h2 className="text-[14px] font-semibold text-[var(--ink)]">Docker engine</h2>
          <span className="font-mono text-xs text-[var(--ink-2)]">{docker.available && next ? `${engineVersion(docker.version)} → ${engineVersion(next)}` : engineVersion(docker.version)}</span>
        </div>
        {!running ? (
          <>
            <span className="max-w-[340px] flex-[1_1_240px] text-right text-xs text-[var(--ink-2)] max-md:text-left">
              {docker.available ? 'Yard and every app stop for about a minute while the engine restarts.' : 'Docker is up to date.'}
            </span>
            {docker.available ? (
              <button type="button" className={OUTLINE_BUTTON} disabled={blocked} onClick={() => setAsking(true)}>
                Update Docker…
              </button>
            ) : null}
          </>
        ) : null}
      </div>
      {offline ? (
        <p role="status" className="flex items-center gap-2 text-[13px] text-[var(--ink)]" data-testid="docker-offline">
          <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
          Yard is restarting with Docker. This page reconnects by itself.
        </p>
      ) : null}
      {last && (running || last.status === 'failed') ? <Steps run={last} /> : null}
      {last ? <Outcome run={last} /> : null}
      {docker.available ? <p className="text-xs text-[var(--ink-2)]">Docker is held back from normal updates. Yard updates it on its own, stopping every app first and checking each one comes back.</p> : null}
      {asking ? (
        <Dialog
          title="Update Docker"
          onClose={() => setAsking(false)}
          footer={
            <>
              <button type="button" className={OUTLINE_BUTTON} onClick={() => setAsking(false)} data-autofocus>
                Cancel
              </button>
              <button type="button" className={CORAL_BUTTON} disabled={busy} onClick={() => void start()}>
                Update Docker
              </button>
            </>
          }
        >
          <div className="flex flex-col gap-2 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
            <p>Every app stops while Docker updates, usually a few minutes. Yard starts them again in order and checks each one is healthy.</p>
            <p className="text-[12.5px] text-[var(--ink-2)]">Docker restarting also stops Yard for a moment. Yard carries on by itself and this page reconnects.</p>
          </div>
        </Dialog>
      ) : null}
    </section>
  );
}
