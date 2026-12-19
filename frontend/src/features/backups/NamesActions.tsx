/**
 * @file NamesActions.tsx
 * @description What can be done with the files chosen by name: put them straight back into the app they came from (when the app takes them: it is running and new enough, else the card says why not), copy the chosen files and folders into a folder on the box under their real names (picked with the folder chooser, a new folder inside it, "Restored 8 Dec 2026" by default), or download one file or one folder (as a zip). Nothing that exists is replaced, in the app or in the folder. When a run ends, the panel says what happened: where the files landed, or how many are back in the app and a way to open it.
 * Used by: RestorePanel.
 */
import { useState } from 'react';
import { getSuiteSwitcher, type IntoAppAnswer } from '@/api';
import { Download, ExternalLink, Folder, RotateCcw } from '@/icons/chrome';
import { plainLog, useJob } from '@/lib/useJob';
import { useDownloadStore } from '@/stores/downloadStore';
import { useRestoreNamesStore } from '@/stores/restoreNamesStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { FolderChooser } from '@/ui/folderpick/FolderChooser';
import { ErrorLine } from '@/ui/Page';
import { useSuiteApps } from '@frameer/shell/suiteApps';
import { ChoiceCard } from './ChoiceCard';
import { DownloadStatus } from './DownloadStatus';
import { JobOutcome } from './JobOutcome';
import { copyLine, intoButton, intoDone, intoLine, intoTitle, intoWhat } from './restoreText';
import { RestoredPlace } from './RestoredPlace';

type Mode = 'app' | 'folder' | null;

interface Props {
  destination: string;
  snapshot: string;
  appName: string;
  /** The app's slug, to find its address for "Open <app>". */
  appSlug?: string;
  /** Whether the files can go straight back into the app, from the names answer. */
  intoApp?: IntoAppAnswer;
}

export function NamesActions({ destination, snapshot, appName, appSlug = '', intoApp }: Props) {
  const chosen = useRestoreNamesStore((s) => s.chosen);
  const error = useRestoreNamesStore((s) => s.error);
  const [mode, setMode] = useState<Mode>(null);
  const finding = useDownloadStore((s) => s.current?.phase === 'finding');
  const [target, setTarget] = useState('');
  const [run, setRun] = useState<{ id: string; kind: 'app' | 'folder'; placed: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const { job, lines } = useJob(run?.id ?? null, { log: true });
  const link = useSuiteApps(getSuiteSwitcher).find((a) => a.app === appSlug);
  const running = job ? job.status === 'queued' || job.status === 'running' : run !== null;
  const one = chosen.length === 1 ? chosen[0] : null;
  const canInto = intoApp?.available === true;
  const count = `${chosen.length} ${chosen.length === 1 ? 'item' : 'items'}`;

  const start = async (kind: 'app' | 'folder') => {
    setBusy(true);
    const store = useRestoreNamesStore.getState();
    const id = kind === 'app' ? await store.restoreInto(destination, snapshot) : await store.restore(destination, snapshot, target, appName);
    setBusy(false);
    if (id) {
      setRun({ id, kind, placed: kind === 'folder' ? target : '' });
      setMode(null);
    }
  };

  return (
    <div className="flex flex-col gap-2.5" data-testid="names-actions">
      <div role="radiogroup" aria-label="What to do with the chosen files" className="flex flex-col gap-2.5">
        {intoApp && (canInto || intoApp.reason) ? (
          <ChoiceCard
            name="restore-names-choice"
            icon={<RotateCcw className="h-4 w-4" aria-hidden="true" />}
            checked={mode === 'app'}
            onChange={() => setMode('app')}
            disabled={running || chosen.length === 0 || !canInto}
            title={intoTitle(appName)}
            line={canInto ? intoLine(appName) : intoApp.reason}
          >
            {mode === 'app' ? <p className="text-[12.5px] text-[var(--ink-2)]">{intoWhat(appName)}</p> : null}
          </ChoiceCard>
        ) : null}
        <ChoiceCard
          name="restore-names-choice"
          icon={<Folder className="h-4 w-4" aria-hidden="true" />}
          checked={mode === 'folder'}
          onChange={() => setMode('folder')}
          disabled={running || chosen.length === 0}
          title="Copy to a folder…"
          line={copyLine(appName, canInto)}
        >
          {mode === 'folder' ? (
            <>
              <FolderChooser onChange={setTarget} />
              <p className="text-[12.5px] text-[var(--ink-2)]">Nothing there is replaced: a name that is already taken gets “(2)”.</p>
            </>
          ) : null}
        </ChoiceCard>
      </div>
      {chosen.length === 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">Tick a file or folder above to {canInto ? 'put it back, copy it to a folder or download it' : 'download it or copy it to a folder'}.</p> : null}
      <div className="flex flex-wrap items-center gap-2">
        {mode === 'app' ? (
          <button type="button" className={CORAL_BUTTON} disabled={busy || running || chosen.length === 0} onClick={() => void start('app')}>
            {busy ? 'Starting…' : intoButton(chosen.length)}
          </button>
        ) : null}
        {mode === 'folder' ? (
          <button type="button" className={CORAL_BUTTON} disabled={busy || running || !target.startsWith('/') || chosen.length === 0} onClick={() => void start('folder')}>
            {busy ? 'Starting…' : `Copy ${count}`}
          </button>
        ) : null}
        <button
          type="button"
          className={OUTLINE_BUTTON}
          disabled={running || finding || one === null}
          onClick={() => one && void useRestoreNamesStore.getState().download(destination, snapshot, one)}
          title={one === null ? 'Choose one file or folder to download' : undefined}
        >
          <Download className="h-4 w-4" aria-hidden="true" />
          {finding ? 'Finding…' : 'Download'}
        </button>
      </div>
      <ErrorLine message={error} />
      <DownloadStatus />
      {run ? (
        <div className="flex flex-col gap-1.5">
          <JobOutcome
            job={job}
            doing={run.kind === 'app' ? 'Putting back' : 'Copying'}
            done={run.kind === 'app' ? intoDone(appName, plainLog(lines)) : 'Done. The files are copied.'}
          />
          {job?.status === 'succeeded' && run.kind === 'folder' && run.placed ? <RestoredPlace target={run.placed} /> : null}
          {job?.status === 'succeeded' && run.kind === 'app' && link ? (
            <a href={link.url} target="_blank" rel="noopener" className={`${OUTLINE_BUTTON} self-start`}>
              Open {appName}
              <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
            </a>
          ) : null}
          {!running && lines.length > 0 ? (
            <ul aria-label="What was restored" className="m-0 flex list-none flex-col gap-0.5 p-0 text-[12.5px] text-[var(--ink-2)]">
              {plainLog(lines).filter((l) => l !== 'Finished.').map((l, i) => (
                <li key={i}>{l}</li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
