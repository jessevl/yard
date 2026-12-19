/**
 * @file JobEditor.tsx
 * @description Create or change a backup as three steps: What (apps, folders and Yard's own settings, each with how it is copied; an app's own files folder comes with it behind a switch), Where (one or more destinations as check cards) and When (daily, weekly or a cron line, and how many restore points to keep), with the name at the top (suggested from what was picked) and the problems said beside Cancel and Create. The settings backup cannot be deleted and only its schedule, places and retention change. Problems are said before anything is sent.
 * Used by: the Backups page.
 */
import { useEffect, useState, type FormEvent } from 'react';
import type { BackupJob, Consistency, Destination } from '@/api';
import { useStorageMap } from '@/lib/useStorageMap';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { TextField } from '@/ui/fields';
import { Step, Steps, type StepState } from '@frameer/components/ui/Steps';
import { filesBroughtBy } from './appFolders';
import { chosenTotal } from './backupViews';
import { draftOf, draftProblem, emptyDraft, foldersOf, inputOf, type JobDraft } from './jobForm';
import { JobWhatStep } from './JobWhatStep';
import { JobWhenStep } from './JobWhenStep';
import { JobWhereStep } from './JobWhereStep';
import { folderName, placeNamesOf, suggestName } from './jobName';

const FORM_ID = 'job-form';

interface Props {
  /** The backup to change; omitted for a new one. */
  job?: BackupJob;
  destinations: readonly Destination[];
  /** Apps and folders to start with (from "Add to a backup"). */
  preset?: { apps?: string[]; folders?: string[] };
  onClose: () => void;
}

export function JobEditor({ job, destinations, preset, onClose }: Props) {
  const apps = useAppsStore((s) => s.list?.apps ?? []).filter((a) => a.managed);
  const { map } = useStorageMap();
  const [draft, setDraft] = useState<JobDraft>(() => {
    if (job) return draftOf(job);
    const base = emptyDraft(destinations.length === 1 && destinations[0] ? [destinations[0].id] : []);
    for (const slug of preset?.apps ?? []) base.apps[slug] = 'auto';
    base.folders = (preset?.folders ?? []).join('\n');
    return base;
  });
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // The name follows what was picked until the person types their own (a saved backup keeps its name).
  const [named, setNamed] = useState(Boolean(job));
  const system = job?.system ?? false;
  const set = <K extends keyof JobDraft>(key: K, value: JobDraft[K]) => setDraft((d) => ({ ...d, [key]: value }));

  const coverage = useBackupsStore((s) => s.coverage);
  useEffect(() => {
    void useAppsStore.getState().loadList();
    if (!useBackupsStore.getState().coverage) void useBackupsStore.getState().loadCoverage();
  }, []);

  const toggleApp = (slug: string, on: boolean) =>
    setDraft((d) => {
      const next = { ...d.apps };
      if (on) next[slug] = d.dumpMode;
      else delete next[slug];
      return { ...d, apps: next };
    });
  const toggleDestination = (id: string, on: boolean) => set('destinations', on ? [...draft.destinations, id] : draft.destinations.filter((d) => d !== id));
  const retention = (key: 'daily' | 'weekly' | 'monthly', value: string) => set('retention', { ...draft.retention, [key]: value === '' ? Number.NaN : Number(value) });

  const folders = foldersOf(draft.folders);
  const placeNames = placeNamesOf(destinations, draft.destinations);
  const suggestion = suggestName({
    apps: Object.keys(draft.apps).map((slug) => apps.find((a) => a.slug === slug)?.name ?? slug),
    folders: folders.map((f) => folderName(map, f)),
    settings: draft.settings,
    places: placeNames,
    kind: draft.kind,
    time: draft.time,
  });
  const shown: JobDraft = named ? draft : { ...draft, name: suggestion };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const problem = draftProblem(shown, system);
    if (problem) {
      setError(problem);
      return;
    }
    setBusy(true);
    setError(null);
    const failure = await useBackupsStore.getState().saveJob(inputOf(shown), job?.id);
    setBusy(false);
    if (failure) setError(failure);
    else onClose();
  };

  const hasWhat = system || Object.keys(draft.apps).length > 0 || folders.length > 0 || draft.settings;
  const hasWhere = draft.destinations.length > 0;
  const state = (done: boolean, ready: boolean): StepState => (done ? 'done' : ready ? 'current' : 'todo');
  const what = state(hasWhat, true);
  const where = state(hasWhere, hasWhat);
  const when = state(false, hasWhat && hasWhere);

  return (
    <Dialog
      title={job ? `Change ${job.name}` : 'New backup'}
      onClose={onClose}
      size="xl"
      footer={
        <div className="flex w-full min-w-0 flex-wrap items-center gap-2.5">
          <div className="min-w-full empty:hidden sm:min-w-0 sm:flex-[1_1_200px]">
            <ErrorLine message={error} />
          </div>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form={FORM_ID} disabled={busy} className={CORAL_BUTTON}>
            {busy ? 'Saving…' : job ? 'Save' : 'Create'}
          </button>
        </div>
      }
    >
      <form id={FORM_ID} onSubmit={(event) => void submit(event)} aria-label="Backup" noValidate className="flex flex-col gap-4">
        <p className="text-[13px] text-[var(--ink-2)]">Nothing runs until you press {job ? 'Save' : 'Create'}.</p>
        <TextField
          label="Name"
          value={shown.name}
          readOnly={system}
          autoComplete="off"
          placeholder="Name this backup"
          help={named || !suggestion ? undefined : 'Suggested from your choices. Type to use your own.'}
          onChange={(e) => {
            setNamed(true);
            set('name', e.target.value);
          }}
        />
        <Steps label="Backup steps">
          <Step state={what} title="What">
            {system ? (
              <p className="text-[13px] text-[var(--ink-2)]">
                This backup keeps Yard’s database, compose files and the host’s user and share settings, enough to rebuild this box. What it covers is fixed.
              </p>
            ) : (
              <JobWhatStep
                draft={draft}
                apps={apps}
                map={map}
                coverage={coverage}
                startOpen={!job && (apps.length === 0 || folders.length > 0 || Object.keys(draft.apps).length === 0)}
                onApp={toggleApp}
                onCopy={(slug, how: Consistency) => setDraft((d) => ({ ...d, apps: { ...d.apps, [slug]: how } }))}
                onFiles={(slug, on) => setDraft((d) => ({ ...d, skipFiles: on ? d.skipFiles.filter((s) => s !== slug) : [...d.skipFiles, slug] }))}
                onFolders={(text) => set('folders', text)}
                onSettings={(on) => set('settings', on)}
              />
            )}
          </Step>
          <Step state={where} title="Where">
            <JobWhereStep destinations={destinations} chosen={draft.destinations} map={map} onToggle={toggleDestination} />
          </Step>
          <Step state={when} title="When">
            <JobWhenStep draft={draft} system={system} total={chosenTotal(map, Object.keys(draft.apps), [...folders, ...filesBroughtBy(coverage, Object.keys(draft.apps), draft.skipFiles)])} placeNames={placeNames} set={set} onRetention={retention} />
          </Step>
        </Steps>
      </form>
    </Dialog>
  );
}
