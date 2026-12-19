/**
 * @file RestoreActions.tsx
 * @description What can be done with a chosen restore point: restore the whole app (typed slug), restore the chosen files in place (typed `overwrite`, because it replaces what is there), restore them into a folder picked with the folder chooser (a new folder inside it by default; nothing is replaced), or download them (a folder as a zip; the browser saves it). Each says what it will do before the person confirms; the restore itself runs as a job that is followed here.
 * Used by: RestorePanel.
 */
import { useState } from 'react';
import { Download } from '@/icons/chrome';
import { useJob } from '@/lib/useJob';
import { useDownloadStore } from '@/stores/downloadStore';
import { useRestoreStore } from '@/stores/restoreStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { FolderChooser } from '@/ui/folderpick/FolderChooser';
import { ErrorLine } from '@/ui/Page';
import { ChoiceCard } from './ChoiceCard';
import { DownloadStatus } from './DownloadStatus';
import { JobOutcome } from './JobOutcome';
import { RestoredPlace } from './RestoredPlace';

type Mode = 'app' | 'inplace' | 'folder' | null;

interface Props {
  destination: string;
  snapshot: string;
  /** The app's slug when the restore point holds an app. */
  app: string | null;
  appName: string | null;
  /** Everything restores the whole app; some files restores the chosen paths. */
  scope: 'everything' | 'some';
  /** The chosen paths; empty means nothing is chosen. */
  paths: readonly string[];
  /** The folder being browsed, used for a download when nothing is chosen. */
  dir: string;
  pointTime: string;
}

export function RestoreActions({ destination, snapshot, app, appName, scope, paths, dir, pointTime }: Props) {
  const [mode, setMode] = useState<Mode>(null);
  const finding = useDownloadStore((s) => s.current?.phase === 'finding');
  const [typed, setTyped] = useState('');
  const [target, setTarget] = useState('');
  const [landed, setLanded] = useState('');
  const [jobId, setJobId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const { job } = useJob(jobId);
  const error = useRestoreStore((s) => s.error);
  const running = job ? job.status === 'queued' || job.status === 'running' : jobId !== null;

  const choose = (next: Mode) => {
    setMode(mode === next ? null : next);
    setTyped('');
  };

  const start = async () => {
    const store = useRestoreStore.getState();
    setBusy(true);
    let id: string | null = null;
    if (mode === 'app' && app) id = await store.restoreApp(destination, snapshot, app, typed);
    if (mode === 'inplace') id = await store.restoreFiles(destination, snapshot, [...paths], { confirm: typed });
    if (mode === 'folder') id = await store.restoreFiles(destination, snapshot, [...paths], { target });
    setBusy(false);
    if (id) {
      setJobId(id);
      setLanded(mode === 'folder' ? target : '');
      setMode(null);
      setTyped('');
    }
  };

  const downloadPath = paths.length === 1 ? paths[0] : paths.length === 0 ? dir : null;
  const ready = mode === 'app' ? typed === app : mode === 'inplace' ? typed === 'overwrite' && paths.length > 0 : mode === 'folder' ? target.startsWith('/') && paths.length > 0 : false;

  const placed = scope === 'some' && paths.length > 0;
  return (
    <div className="flex flex-col gap-2.5">
      {scope === 'everything' && app ? (
        <ChoiceCard
          name="restore-to"
          checked={mode === 'app'}
          onChange={() => choose('app')}
          disabled={running}
          title="Where it was"
          line={`${appName ?? app} is stopped, put back as on ${pointTime} and started again`}
        >
          {mode === 'app' ? (
            <>
              <p className="text-[12.5px] text-[var(--ink)]">Anything it saved since then is replaced.</p>
              <TextField label={`Type ${app} to confirm`} value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} data-autofocus />
            </>
          ) : null}
        </ChoiceCard>
      ) : (
        <>
          <ChoiceCard name="restore-to" checked={mode === 'folder'} onChange={() => choose('folder')} disabled={running || !placed} title="Another folder" line="Nothing there is replaced">
            {mode === 'folder' ? (
              <>
                <FolderChooser onChange={setTarget} />
                <p className="text-[12.5px] text-[var(--ink-2)]">The files keep their original paths below it. Nothing that exists is replaced.</p>
              </>
            ) : null}
          </ChoiceCard>
          <ChoiceCard
            name="restore-to"
            checked={mode === 'inplace'}
            onChange={() => choose('inplace')}
            disabled={running || !placed}
            title="Back in their place"
            line="Replaces what is there now; you type overwrite to confirm"
          >
            {mode === 'inplace' ? (
              <>
                <p className="text-[12.5px] text-[var(--ink)]">
                  {paths.length} chosen {paths.length === 1 ? 'item goes' : 'items go'} back where {paths.length === 1 ? 'it was' : 'they were'}, replacing what is there now.
                </p>
                <TextField label="Type overwrite to confirm" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} data-autofocus />
              </>
            ) : null}
          </ChoiceCard>
          {paths.length === 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">Tick a file or folder above to put it back or download it.</p> : null}
        </>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {mode ? (
          <button type="button" className={CORAL_BUTTON} disabled={!ready || busy} onClick={() => void start()}>
            {busy ? 'Starting…' : mode === 'app' ? `Restore ${appName ?? app}` : mode === 'inplace' ? 'Replace files' : 'Restore files'}
          </button>
        ) : null}
        <button
          type="button"
          className={OUTLINE_BUTTON}
          disabled={running || finding || downloadPath === null || downloadPath === ''}
          onClick={() => downloadPath && void useRestoreStore.getState().download(destination, snapshot, downloadPath)}
          title={downloadPath === null ? 'Choose one file or folder to download' : undefined}
        >
          <Download className="h-4 w-4" aria-hidden="true" />
          {finding ? 'Finding…' : 'Download'}
        </button>
      </div>
      <ErrorLine message={error} />
      <DownloadStatus />
      {jobId ? <JobOutcome job={job} doing="Restoring" done="Restored." /> : null}
      {jobId && landed && job?.status === 'succeeded' ? <RestoredPlace target={landed} /> : null}
    </div>
  );
}
