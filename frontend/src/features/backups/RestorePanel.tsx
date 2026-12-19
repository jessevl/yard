/**
 * @file RestorePanel.tsx
 * @description The restore side panel: pick where to read from, see how much changed in each restore point (the bars), what to restore (an app, a folder or Yard's settings) and a restore point, browse what it holds, and choose what to do with it (RestoreActions). Reading a restore point changes nothing.
 * Used by: the Backups page, through the shell's side panel slot.
 */
import { useEffect, useMemo, useState } from 'react';
import type { BackupJob, Destination } from '@/api';
import { ChevronLeft } from '@/icons/chrome';
import { fileKind } from './fileKind';
import { KIND_ICON } from './kindIcons';
import { formatBytes, formatDateTime } from '@/lib/format';
import { useRestoreNamesStore } from '@/stores/restoreNamesStore';
import { useRestoreStore } from '@/stores/restoreStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { SelectField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { PanelNote } from '@/ui/Property';
import { destinationsText, folderLabel, scheduleText, EVERYTHING, sourceOptions, sourcesText, type SourceOption } from '@/lib/backupText';
import { Step, Steps, type StepState } from '@frameer/components/ui/Steps';
import { ChoiceCard } from './ChoiceCard';
import { NamesActions } from './NamesActions';
import { NamesBrowser } from './NamesBrowser';
import { RestoreActions } from './RestoreActions';
import { RestoreEverything } from './RestoreEverything';
import { RestorePointRows } from './RestorePointRows';
import { RestoreChart } from './RestoreChart';
import { RestoreSettings } from './RestoreSettings';
import { introText, lastStepTitle, someLine } from './restoreText';

interface Props {
  /** Restoring from a backup: its sources and the destinations it writes to. */
  job?: BackupJob;
  destinations: readonly Destination[];
  appNames: Record<string, string>;
  /** The backups to choose between (the panel then asks which one first); without it the panel is for `job` alone. */
  jobs?: readonly BackupJob[];
  /** Restoring straight from a destination: what to offer (from the restore points it holds); with a job these replace the job's. */
  options?: readonly SourceOption[];
}

/** The top level of a restore point holds whole paths of the box; the two Yard makes for itself get plain names (the path stays as the tooltip). */
function rootName(name: string, top: boolean, appNames: Record<string, string>): string {
  if (!top) return name;
  const slug = /\/yard\/apps\/([^/]+)$/.exec(name)?.[1];
  if (slug) return `${appNames[slug] ?? slug} and its data`;
  if (/\/backup-cache\/staging\/[^/]+$/.test(name)) return 'Yard’s own settings and database';
  if (/\/yard\/apps$/.test(name)) return 'App data';
  // A folder saved from the box is stored under its whole path: show the folder's own name, the path stays in the tooltip.
  return name.startsWith('/') ? folderLabel(name) : name;
}

/** Where the person is in a restore point, in words: "Photos › 2024 › Summer holiday" (the whole path stays in the heading's tooltip). */
function crumbs(dir: string, source: string): string {
  const root = source.startsWith('folder:') ? source.slice(7).replace(/\/$/, '') : '';
  const rest = root && dir.startsWith(root) ? dir.slice(root.length) : dir;
  const parts = rest.split('/').filter(Boolean);
  const top = root ? [folderLabel(root)] : [];
  return [...top, ...(root ? parts : parts.slice(-2))].join(' › ');
}

/** When a backup that never ran will first run, in words ("tonight at 02:00"). */
function firstRun(job: BackupJob): string {
  const { schedule, status } = job;
  if (schedule.kind === 'daily') return `tonight at ${schedule.time}`;
  return status.nextRun ? formatDateTime(status.nextRun) : scheduleText(schedule).toLowerCase();
}

/** The restore panel: with several backups it first asks which one, then shows that backup's items and restore points. */
export function RestorePanel(props: Props) {
  const { jobs = [], job: first, destinations, appNames } = props;
  const [jobId, setJobId] = useState(first?.id ?? '');
  const job = jobs.find((j) => j.id === jobId) ?? first;
  return (
    <div className="flex flex-col">
      {jobs.length > 1 ? (
        <div className="px-[18px] pt-[18px]">
          <SelectField label="Which backup" value={job?.id ?? ''} onChange={(e) => setJobId(e.target.value)} help={job ? `${sourcesText(job.sources, appNames)} · to ${destinationsText(job, destinations)}` : undefined}>
            {jobs.map((j) => (
              <option key={j.id} value={j.id}>
                {j.name}
              </option>
            ))}
          </SelectField>
        </div>
      ) : null}
      <RestoreBody key={job?.id ?? 'none'} {...props} job={job} />
    </div>
  );
}

function RestoreBody({ job, destinations, appNames, options: given }: Props) {
  const options = useMemo(() => (given ? [...given] : job ? sourceOptions(job, appNames) : []), [given, job, appNames]);
  const usable = job ? destinations.filter((d) => job.destinations.includes(d.id)) : [...destinations];
  const [destination, setDestination] = useState(usable.find((d) => d.available)?.id ?? usable[0]?.id ?? '');
  const [source, setSource] = useState((options.find((o) => o.value !== EVERYTHING) ?? options[0])?.value ?? '');
  const [snapshot, setSnapshot] = useState('');
  const [chosen, setChosen] = useState<string[]>([]);
  const [scopeChoice, setScope] = useState<'everything' | 'some' | null>(null);
  const [showStored, setShowStored] = useState(false);
  const names = useRestoreNamesStore((s) => s.names);
  const points = useRestoreStore((s) => s.points);
  const files = useRestoreStore((s) => s.files);
  const dir = useRestoreStore((s) => s.dir);
  const error = useRestoreStore((s) => s.error);
  const current = usable.find((d) => d.id === destination);

  const all = source === EVERYTHING;
  const settings = source === 'settings';

  useEffect(() => {
    if (!destination || !source || all || !current?.available) return;
    void useRestoreStore.getState().loadPoints(destination, source);
    return () => useRestoreStore.getState().reset();
  }, [destination, source, all, current?.available]);

  useEffect(() => {
    const first = points?.[0];
    // eslint-disable-next-line react-hooks/set-state-in-effect -- the newest restore point is chosen when the list arrives
    setSnapshot(first ? first.id : '');
    setChosen([]);
  }, [points]);

  const app = options.find((o) => o.value === source)?.app ?? null;

  useEffect(() => {
    if (destination && snapshot && !settings) void useRestoreStore.getState().browse(destination, snapshot);
  }, [destination, snapshot, settings]);

  // An app that publishes the names of its files may have them in this restore point: ask once per restore point.
  useEffect(() => {
    if (!destination || !snapshot || !app) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- the raw list is the default again for each restore point
    setShowStored(false);
    void useRestoreNamesStore.getState().load(destination, snapshot);
    return () => useRestoreNamesStore.getState().reset();
  }, [destination, snapshot, app]);

  const point = points?.find((p) => p.id === snapshot);
  const toggle = (path: string) => setChosen((c) => (c.includes(path) ? c.filter((p) => p !== path) : [...c, path]));
  const open = (path: string) => {
    setChosen([]);
    void useRestoreStore.getState().browse(destination, snapshot, path);
  };
  const up = dir.includes('/') && dir.lastIndexOf('/') > 0 ? dir.slice(0, dir.lastIndexOf('/')) : undefined;

  const scope = app ? (scopeChoice ?? 'everything') : 'some';
  const state = (done: boolean, ready: boolean): StepState => (done ? 'done' : ready ? 'current' : 'todo');
  const fromState = state(false, true);
  const namesChosen = useRestoreNamesStore((s) => s.chosen.length);
  const whatState = state(scope === 'everything' || chosen.length > 0 || namesChosen > 0, Boolean(snapshot));
  const dirLabel = dir ? crumbs(dir, source) : 'In this restore point';
  const byName = Boolean(app && names?.available && !showStored);
  const namesPending = Boolean(app && names === null);
  const noNames = app && names && !names.available && names.reason ? names.reason : '';

  const appName = app ? (appNames[app] ?? app) : null;
  const can = { appName, byName: Boolean(app && (names?.available ?? false) && !showStored), some: scope === 'some', into: Boolean(names?.intoApp?.available) };
  return (
    <div className="flex flex-col gap-3.5 p-[18px]" data-testid="restore-panel">
      {all ? null : (
      <div className="flex flex-col gap-1.5 text-[13px] text-[var(--ink-2)]" data-testid="restore-intro">
        {(settings ? 'Pick a day, then put Yard’s settings back as they were. Nothing changes until you confirm.' : introText(can)).split('\n').map((line) => (
          <p key={line}>{line}</p>
        ))}
      </div>
      )}
      {usable.length > 1 ? (
        <SelectField label="Read from" value={destination} onChange={(e) => setDestination(e.target.value)}>
          {usable.map((d) => (
            <option key={d.id} value={d.id}>
              {d.name}
              {d.available ? '' : ' (not reachable)'}
            </option>
          ))}
        </SelectField>
      ) : null}
      {current && !current.available ? (
        <PanelNote>
          {current.name} cannot be reached right now{current.reason ? `: ${current.reason}` : '.'}
        </PanelNote>
      ) : null}
      <SelectField
        label="What to restore"
        value={source}
        onChange={(e) => {
          setSource(e.target.value);
          setScope(null);
        }}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </SelectField>
      <ErrorLine message={error} />
      {all && job && current ? <RestoreEverything key={`${job.id}-${destination}`} jobId={job.id} destination={destination} destinationName={current.name} appNames={appNames} /> : null}
      {all ? null : (
      <Steps label="Restore steps">
        <Step state={snapshot ? 'done' : fromState} title={point ? `Pick a day · ${formatDateTime(point.time)}` : 'Pick a day'}>
          {points === null ? <PanelNote>Reading the restore points…</PanelNote> : null}
          {points?.length === 0 ? <PanelNote>{job && job.status.status === 'never' ? `No restore points yet. The first backup runs ${firstRun(job)}.` : 'No restore points yet.'}</PanelNote> : null}
          {points && snapshot ? (
            <div className="flex flex-col gap-2.5">
              <RestoreChart points={points} chosen={snapshot} onChoose={setSnapshot} />
              <RestorePointRows points={points} chosen={snapshot} from={current?.name ?? ''} onChoose={setSnapshot} />
            </div>
          ) : null}
        </Step>
        <Step state={whatState} title={settings ? 'Put the settings back' : 'Pick a file or folder'}>
          {snapshot && settings ? <RestoreSettings key={snapshot} destination={destination} snapshot={snapshot} day={point ? formatDateTime(point.time) : 'then'} /> : null}
          {snapshot && !settings ? (
            <div className="flex flex-col gap-2.5">
              {app ? (
                <div role="radiogroup" aria-label="What to bring back" className="flex flex-col gap-2">
                  <ChoiceCard
                    checked={scope === 'everything'}
                    onChange={() => setScope('everything')}
                    title="Everything"
                    line={`${appNames[app] ?? app} and its data, as they were`}
                    size={point?.bytes ? formatBytes(point.bytes) : ''}
                  />
                  <ChoiceCard
                    checked={scope === 'some'}
                    onChange={() => setScope('some')}
                    title="Some files"
                    line={someLine(can, can.byName ? namesChosen : chosen.length)}
                    size=""
                  />
                </div>
              ) : null}
              {scope === 'some' && byName && names ? <NamesBrowser destination={destination} snapshot={snapshot} names={names} onShowStored={() => setShowStored(true)} /> : null}
              {scope === 'some' && app && names?.available && showStored ? (
                <button type="button" onClick={() => setShowStored(false)} className="self-start rounded-sm text-[13px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                  Show names
                </button>
              ) : null}
              {scope === 'some' && noNames ? <PanelNote>{noNames}</PanelNote> : null}
              {scope === 'some' && namesPending ? <PanelNote>Reading the names…</PanelNote> : null}
              {(scope === 'some' && !byName && !namesPending) || !app ? (
                <>
                  <div className="flex items-center gap-2">
                    <h3 title={dir} className="min-w-0 flex-1 truncate text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">{dirLabel}</h3>
                    {dir ? (
                      <button type="button" className={OUTLINE_BUTTON} onClick={() => open(up ?? '')} aria-label="Up one folder">
                        <ChevronLeft className="h-4 w-4" aria-hidden="true" />
                      </button>
                    ) : null}
                  </div>
                  {files === null ? <PanelNote>Reading the files…</PanelNote> : null}
                  {files?.length === 0 ? <PanelNote>Nothing here.</PanelNote> : null}
                  <ul aria-label="Files in the restore point" className="flex flex-col gap-1">
                    {files?.map((f) => (
                      <li key={f.path} title={f.path} className="flex min-h-9 items-center gap-2 rounded-[var(--radius-tree)] border border-[var(--line)] bg-[var(--paper-2)] px-2.5 text-[13px]">
                        <input type="checkbox" aria-label={`Choose ${f.name}`} checked={chosen.includes(f.path)} onChange={() => toggle(f.path)} className="h-4 w-4 accent-[var(--coral-strong)]" />
                        {(() => {
                          const Icon = KIND_ICON[fileKind(f.name, f.type)];
                          return <Icon className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />;
                        })()}
                        {f.type === 'dir' ? (
                          <button
                            type="button"
                            className="min-w-0 flex-1 truncate rounded-sm text-left text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
                            onClick={() => open(f.path)}
                          >
                            {rootName(f.name, dir === '', appNames)}
                          </button>
                        ) : (
                          <span className="min-w-0 flex-1 truncate text-[var(--ink)]">{rootName(f.name, dir === '', appNames)}</span>
                        )}
                        <span className="text-xs tabular-nums text-[var(--ink-2)]">{f.type === 'dir' ? '' : formatBytes(f.size)}</span>
                      </li>
                    ))}
                  </ul>
                </>
              ) : null}
            </div>
          ) : null}
        </Step>
        {settings ? null : (
        <Step state={whatState === 'done' ? 'current' : 'todo'} title={lastStepTitle(can)}>
          {snapshot && scope === 'some' && byName ? <NamesActions destination={destination} snapshot={snapshot} appName={app ? (appNames[app] ?? app) : ''} appSlug={app ?? ''} intoApp={names?.intoApp} /> : null}
          {snapshot && !(scope === 'some' && byName) ? (
            <RestoreActions
              destination={destination}
              snapshot={snapshot}
              app={app}
              appName={app ? (appNames[app] ?? app) : null}
              scope={scope}
              paths={chosen}
              dir={dir}
              pointTime={point ? formatDateTime(point.time) : 'then'}
            />
          ) : null}
        </Step>
        )}
      </Steps>
      )}
    </div>
  );
}
