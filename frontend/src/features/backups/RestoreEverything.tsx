/**
 * @file RestoreEverything.tsx
 * @description Putting a whole backup back: pick a day (a run of this backup at this destination that made restore points), tick the parts of that run (apps, folders, Yard's settings; all ticked), type `restore everything`, and follow the one job that puts them back, apps first, folders next, settings last. When settings were included the restart is offered once the job succeeded (RestartOffer).
 * Used by: RestorePanel.
 */
import { useEffect, useState } from 'react';
import { listRuns, requestErrorMessage, type RestorePoint, type RunView } from '@/api';
import { folderLabel } from '@/lib/backupText';
import { formatDateTime } from '@/lib/format';
import { plainLog, useJob } from '@/lib/useJob';
import { useRestoreStore } from '@/stores/restoreStore';
import { CORAL_BUTTON } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { PanelNote } from '@/ui/Property';
import { JobOutcome } from './JobOutcome';
import { RestartOffer } from './RestartOffer';
import { RestorePointRows } from './RestorePointRows';

interface Props {
  jobId: string;
  destination: string;
  destinationName: string;
  appNames: Record<string, string>;
}

/** The name and the one line of what happens to a part of a run. */
function partText(source: string, appNames: Record<string, string>): { name: string; line: string } {
  if (source === 'settings') return { name: 'Yard’s own settings', line: 'Last. Yard restarts and everyone signs in again.' };
  if (source.startsWith('app:')) {
    const slug = source.slice(4);
    return { name: appNames[slug] ?? slug, line: 'Stopped, put back as it was, started again.' };
  }
  return { name: folderLabel(source.slice(7)), line: 'Files put back in place. Files added since stay; changed ones are replaced.' };
}

const rank = (source: string) => (source.startsWith('app:') ? 0 : source === 'settings' ? 2 : 1);

/** A run, shaped like a restore point so the day rows can show it. */
const asPoint = (r: RunView): RestorePoint => ({ id: r.id, shortId: r.id, time: r.startedAt, hostname: '', paths: [], tags: [], bytes: r.totalBytes, added: r.changedBytes, source: '', job: r.job, preUpdate: false });

export function RestoreEverything({ jobId, destination, destinationName, appNames }: Props) {
  const [runs, setRuns] = useState<RunView[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [runId, setRunId] = useState('');
  const [unticked, setUnticked] = useState<string[]>([]);
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const [started, setStarted] = useState<{ jobId: string; restartRequired: boolean } | null>(null);
  const error = useRestoreStore((s) => s.error);
  const { job, lines } = useJob(started?.jobId ?? null, { log: true });

  useEffect(() => {
    let live = true;
    listRuns(jobId, 100)
      .then((all) => {
        if (!live) return;
        const usable = all
          .filter((r) => r.destination === destination && (r.status === 'succeeded' || r.status === 'warning') && r.snapshots.length > 0)
          .sort((a, b) => b.startedAt.localeCompare(a.startedAt));
        setRuns(usable);
        setRunId(usable[0]?.id ?? '');
      })
      .catch((e: unknown) => live && (setRuns([]), setProblem(requestErrorMessage(e, 'Yard could not read the backup runs.'))));
    return () => {
      live = false;
    };
  }, [jobId, destination]);

  const run = runs?.find((r) => r.id === runId);
  const parts = [...(run?.snapshots ?? [])].sort((a, b) => rank(a.source) - rank(b.source)).map((s) => s.source);
  const chosen = parts.filter((p) => !unticked.includes(p));
  const running = job ? job.status === 'queued' || job.status === 'running' : started !== null;
  const ready = typed === 'restore everything' && chosen.length > 0 && !busy;

  const start = async () => {
    setBusy(true);
    const result = await useRestoreStore.getState().restoreEverything(destination, runId, chosen, typed);
    setBusy(false);
    if (result) setStarted({ jobId: result.jobId, restartRequired: result.restartRequired });
  };

  return (
    <div className="flex flex-col gap-3" data-testid="restore-everything">
      <p className="text-[13px] text-[var(--ink-2)]">Pick a day, then choose what comes back. Apps are put back first, folders next and Yard’s settings last. Nothing changes until you confirm.</p>
      <ErrorLine message={problem} />
      {runs === null ? <PanelNote>Reading the backups…</PanelNote> : null}
      {runs?.length === 0 && !problem ? <PanelNote>This backup has no restore points at {destinationName} yet.</PanelNote> : null}
      {run ? (
        <>
          <h3 className="text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">Pick a day · {formatDateTime(run.startedAt)}</h3>
          <RestorePointRows points={runs?.map(asPoint) ?? []} chosen={runId} from={destinationName} onChoose={(id) => (setRunId(id), setUnticked([]))} />
          <ul aria-label="What to put back" className="flex flex-col gap-1.5">
            {parts.map((p) => {
              const { name, line } = partText(p, appNames);
              return (
                <li key={p}>
                  <label className="flex cursor-pointer items-start gap-2.5 rounded-2xl border border-[var(--line)] bg-[var(--paper)] px-3.5 py-2.5">
                    <input
                      type="checkbox"
                      aria-label={name}
                      checked={!unticked.includes(p)}
                      disabled={running || started !== null}
                      onChange={() => setUnticked((u) => (u.includes(p) ? u.filter((x) => x !== p) : [...u, p]))}
                      className="mt-0.5 h-4 w-4 accent-[var(--coral-strong)]"
                    />
                    <span className="min-w-0 flex-1">
                      <span className="block text-[13.5px] font-[650] text-[var(--ink)]">{name}</span>
                      <span className="block text-xs text-[var(--ink-2)]">{line}</span>
                    </span>
                  </label>
                </li>
              );
            })}
          </ul>
          {started ? null : (
            <>
              <TextField label="Type restore everything to confirm" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
              <ErrorLine message={error} />
              <div>
                <button type="button" className={CORAL_BUTTON} disabled={!ready} onClick={() => void start()}>
                  {busy ? 'Starting…' : 'Put everything back'}
                </button>
              </div>
            </>
          )}
        </>
      ) : null}
      {started ? <JobOutcome job={job} doing="Putting back" done="Everything you chose is back." /> : null}
      {started && lines.length > 0 ? (
        <pre aria-label="What happened" className="max-h-56 overflow-auto whitespace-pre-wrap rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-3 py-2 text-xs text-[var(--ink-2)]">
          {plainLog(lines).join('\n')}
        </pre>
      ) : null}
      {started?.restartRequired && job?.status === 'succeeded' ? <RestartOffer canRestart /> : null}
    </div>
  );
}
