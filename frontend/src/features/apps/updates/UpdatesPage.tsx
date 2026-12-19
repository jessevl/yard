/**
 * @file UpdatesPage.tsx
 * @description The Apps pane's Updates page: the gate with a crate per app that has an update above every app Yard manages that has a newer image, with what changes (service, now and new), its update policy and when it was last checked. A row opens Review update; its "…" menu has Review, Check now and Open app; "Check now" in the header asks the registries about every app, and "Update all" asks first (the apps in the order they will update, what changes in each, and whether a restore point is saved first), then updates them one after the other and stops at the first that fails. Apps that are up to date are listed under the table with their last check. A row follows its own update and says how it ended.
 * Used by: the /updates route.
 */
import { useEffect, useRef, useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import { isFinished, type App, type UpdateState } from '@/api';
import { ExternalLink } from '@/icons/chrome';
import { formatWhen } from '@/lib/format';
import { useJob } from '@/lib/useJob';
import { GatePicture } from '@/pictures/gate';
import { colourKeyOf } from '@/pictures/kit/palette';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { AppIcon, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { RowMenu } from '@/ui/RowMenu';
import { StatusChip } from '@/ui/StatusChip';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { ReviewUpdateDialog } from './ReviewUpdateDialog';
import { digestLine, POLICIES, updateHeadline } from './updateText';

/** What the row's own update is doing, or how it ended; nothing when none ran from here. */
function RunChip({ slug, app, pending }: { slug: string; app: App; pending: boolean }) {
  const run = useUpdatesStore((s) => s.runs[slug]);
  const waiting = useUpdatesStore((s) => s.queue.includes(slug));
  const { job } = useJob(run?.jobId ?? null);
  const handled = useRef<string | null>(null);
  const done = job ? isFinished(job) : false;
  const jobId = run?.jobId ?? null;
  useEffect(() => {
    if (!jobId || !done || handled.current === jobId) return;
    handled.current = jobId;
    void useUpdatesStore.getState().finishRun(slug);
  }, [jobId, done, slug]);
  if (waiting) return <StatusChip status={{ tone: 'neutral', icon: 'dot', label: 'Waiting its turn' }} />;
  if (!run && pending && !app.rolledBack) return null;
  if (!run) return <StatusChip status={app.rolledBack ? { tone: 'warn', icon: 'restart', label: 'Rolled back' } : { tone: 'ok', icon: 'check', label: 'Up to date' }} />;
  if (run.error) return <StatusChip status={{ tone: 'bad', icon: 'x', label: 'Could not start' }} />;
  if (!done) return <StatusChip status={{ tone: 'info', icon: 'spin', label: 'Updating' }} />;
  return <StatusChip status={job?.status === 'succeeded' ? { tone: 'ok', icon: 'check', label: 'Updated' } : { tone: 'bad', icon: 'x', label: 'Failed' }} />;
}

/** The first release-notes link of the images that change. */
function notesOf(state: UpdateState | undefined): string | undefined {
  return state?.images.find((i) => i.available && i.notes)?.notes;
}

/** The first image's headline ("2.4.1 → 2.5.0") and how many more change, so a long list never hides the first line. */
function changes(state: UpdateState): string {
  const list = state.images.filter((i) => i.available);
  const first = list[0];
  if (!first) return '—';
  return list.length > 1 ? `${updateHeadline(first)} and ${list.length - 1} more` : updateHeadline(first);
}

/** The line under the headline: the images that change. The digests behind them are in the tooltip and the Review dialog's details. */
function details(state: UpdateState): string {
  return state.images.filter((i) => i.available).map((i) => i.image.replace(/^(docker\.io\/(library\/)?)/, '')).join(' · ');
}

function digests(state: UpdateState): string {
  return state.images.filter((i) => i.available).map(digestLine).join('\n');
}

/** When the app was last checked: its own time, "Off" when its policy never checks it, "Not yet" when it has had no check, and nothing while the checks are still being read (never another app's time). */
function checkedText(state: UpdateState | undefined, loaded: boolean): string {
  if (state?.checkedAt) return formatWhen(state.checkedAt);
  if (!loaded) return '—';
  return state?.policy === 'off' ? 'Off' : 'Not yet';
}

const policyLabel = (policy: UpdateState['policy']) => POLICIES.find((p) => p.value === policy)?.label ?? policy;

export function UpdatesPage() {
  const router = useRouter();
  const mobile = useIsMobile();
  const apps = useAppsStore((s) => s.list?.apps);
  const error = useAppsStore((s) => s.listError);
  const states = useUpdatesStore((s) => s.states);
  const allError = useUpdatesStore((s) => s.allError);
  const loadedStates = useUpdatesStore((s) => Object.keys(s.states).length > 0 || Boolean(s.allError));
  const checking = useUpdatesStore((s) => Boolean(s.checking['*']));
  const checkError = useUpdatesStore((s) => s.checkError['*']);
  const [reviewing, setReviewing] = useState<string | null>(null);
  const [quick, setQuick] = useState<string | null>(null);
  const [updatingAll, setUpdatingAll] = useState(false);
  const allStopped = useUpdatesStore((s) => s.allStopped);
  const queued = useUpdatesStore((s) => s.queue.length);
  const destinations = useBackupsStore((s) => s.overview?.destinations);
  useEffect(() => {
    void useAppsStore.getState().loadList();
    void useUpdatesStore.getState().loadAll();
    if (!useBackupsStore.getState().overview) void useBackupsStore.getState().load();
  }, []);

  const managed = (apps ?? []).filter((a) => a.managed);
  const pending = managed.filter((a) => states[a.slug]?.available ?? a.updateAvailable);
  const current = managed.filter((a) => !pending.includes(a));
  const target = managed.find((a) => a.slug === reviewing);
  const targetState = reviewing ? states[reviewing] : undefined;
  const quickTarget = managed.find((a) => a.slug === quick);
  const quickState = quick ? states[quick] : undefined;
  const lastChecked = Object.values(states).reduce((latest, s) => (s?.checkedAt && s.checkedAt > latest ? s.checkedAt : latest), '');

  const menu = (app: App) => (
    <RowMenu
      label={`${app.name} actions`}
      items={[
        { label: 'Review update', disabled: !states[app.slug]?.available, onSelect: () => setReviewing(app.slug) },
        { label: 'Skip this version', disabled: !states[app.slug]?.available || !app.source, onSelect: () => void useUpdatesStore.getState().skip(app.slug, true) },
        { label: 'Check now', onSelect: () => void useUpdatesStore.getState().check(app.slug) },
        { label: 'Open app', onSelect: () => router.history.push(`/apps/${app.slug}`) },
      ]}
    />
  );

  const open = (app: App, isPending: boolean) => (isPending ? setReviewing(app.slug) : router.history.push(`/apps/${app.slug}`));

  // On a phone one column: the app and its status on top, what changes under it, then What's new and Review.
  const mobileRow = (app: App, isPending: boolean) => {
    const state = states[app.slug];
    const notes = isPending && state ? notesOf(state) : '';
    return (
      <Row key={app.slug} testId={`update-row-${app.slug}`} onOpen={() => open(app, isPending)}>
        <Cell className="flex flex-col gap-1.5 py-2">
          <span className="flex min-w-0 items-center gap-2.5">
            <AppIcon initials={app.icon.initials} hue={app.icon.hue} app={app} />
            <span className="min-w-0 flex-1">
              <button type="button" onClick={() => open(app, isPending)} className="block max-w-full truncate rounded-sm text-left font-[550] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                {app.name}
              </button>
              {isPending ? null : <span className="block truncate text-xs text-[var(--ink-2)]">{app.version}</span>}
            </span>
            <RunChip slug={app.slug} app={app} pending={isPending} />
          </span>
          {isPending && state ? <span className="text-[13px] font-medium text-[var(--ink)]">{changes(state)}</span> : app.rolledBack ? <span className="text-[13px] text-[var(--ink-2)]">{`Rolled back to ${app.version}`}</span> : null}
          {isPending ? (
            <span className="flex flex-wrap items-center gap-x-3 gap-y-2">
              <button type="button" className={`${CORAL_BUTTON} h-8`} aria-label={`Update ${app.name} now`} disabled={!state?.available} onClick={() => setQuick(app.slug)}>
                Update
              </button>
              <button type="button" className={`${OUTLINE_BUTTON} h-8`} aria-label={`Review update of ${app.name}`} onClick={() => setReviewing(app.slug)}>
                Review
              </button>
              {notes ? (
                <a className="inline-flex items-center gap-1 rounded-sm text-[12.5px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" href={notes} target="_blank" rel="noreferrer">
                  What’s new
                  <ExternalLink className="h-3 w-3" aria-hidden="true" />
                  <span className="sr-only">(new tab)</span>
                </a>
              ) : null}
            </span>
          ) : null}
        </Cell>
        <Cell>{menu(app)}</Cell>
      </Row>
    );
  };

  const row = (app: App, isPending: boolean) => {
    if (mobile) return mobileRow(app, isPending);
    const state = states[app.slug];
    return (
      <Row key={app.slug} testId={`update-row-${app.slug}`} onOpen={() => (isPending ? setReviewing(app.slug) : router.history.push(`/apps/${app.slug}`))}>
        <NameCell
          icon={<AppIcon initials={app.icon.initials} hue={app.icon.hue} app={app} />}
          title={app.name}
          meta={isPending ? (app.rolledBack ? `Rolled back to ${app.version}` : undefined) : app.version}
          onOpen={() => (isPending ? setReviewing(app.slug) : router.history.push(`/apps/${app.slug}`))}
        />
        <Cell className="min-w-0 text-[12px] text-[var(--ink-2)]">
          <span className="flex min-w-0 items-center gap-3">
            <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-[var(--ink)]" title={isPending && state ? changes(state) : undefined}>
              {isPending && state ? changes(state) : app.rolledBack ? `Rolled back to ${app.version}` : '—'}
            </span>
            {isPending && state && notesOf(state) ? (
              <a className="inline-flex flex-shrink-0 items-center gap-1 rounded-sm font-sans text-[12.5px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" href={notesOf(state)} target="_blank" rel="noreferrer">
                What’s new
                <ExternalLink className="h-3 w-3" aria-hidden="true" />
                <span className="sr-only">(new tab)</span>
              </a>
            ) : null}
          </span>
          {isPending && state ? (
            <span className="block min-w-0 truncate font-mono text-[11.5px]" title={`${details(state)}\n${digests(state)}`}>
              {details(state)}
            </span>
          ) : null}
        </Cell>
        <Cell className="text-[13px] text-[var(--ink-2)]">{state ? policyLabel(state.policy) : 'Ask me'}</Cell>
        <Cell className="text-[13px] text-[var(--ink-2)]">{checkedText(state, loadedStates)}</Cell>
        <Cell className="flex items-center gap-2">
          <RunChip slug={app.slug} app={app} pending={isPending} />
          {isPending ? (
            <button type="button" className={`${OUTLINE_BUTTON} h-7`} aria-label={`Review update of ${app.name}`} onClick={() => setReviewing(app.slug)}>
              Review
            </button>
          ) : null}
        </Cell>
        <Cell>{menu(app)}</Cell>
      </Row>
    );
  };

  const columns = mobile ? 'minmax(0,1fr) 40px' : 'minmax(0,1.2fr) minmax(0,2fr) 110px 120px 170px 40px';
  const headers = ['App', 'What changes', 'Policy', 'Checked', 'Status', ''];

  return (
    <Page testId="updates-page">
      <PageHeader
        title="Updates"
        sub={!apps ? 'Reading the apps…' : pending.length ? `${pending.length} ${pending.length === 1 ? 'app has' : 'apps have'} a newer image${lastChecked ? ` · checked ${formatWhen(lastChecked)}` : ''}` : lastChecked ? `Everything is up to date · checked ${formatWhen(lastChecked)}` : 'Yard has not checked yet'}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <button type="button" className={OUTLINE_BUTTON} disabled={checking} onClick={() => void useUpdatesStore.getState().check()}>
              {checking ? 'Checking…' : 'Check now'}
            </button>
            <button
              type="button"
              className={CORAL_BUTTON}
              disabled={pending.length === 0 || queued > 0}
              onClick={() => {
                void useBackupsStore.getState().load();
                setUpdatingAll(true);
              }}
            >
              {queued > 0 ? 'Updating…' : 'Update all'}
            </button>
          </div>
        }
      />
      <GatePicture crates={pending.slice(0, 5).map(colourKeyOf)} className="h-[72px] w-full overflow-hidden rounded-[var(--radius-card)]" />
      <ErrorLine message={error ?? allError ?? checkError ?? allStopped ?? null} />
      {pending.length === 0 ? (
        <EmptyState kind="clear" size="compact" title={apps ? 'Nothing to update' : undefined}>
          {apps ? 'Every app Yard manages runs the newest image of its tag as of the last check. Check now asks the registries again.' : 'Yard is asking Docker.'}
        </EmptyState>
      ) : (
        <Table framed label="Apps with an update" columns={columns} headers={headers} minWidth={mobile ? 0 : 900} hideHeader={mobile} testId="updates-table">
          {pending.map((app) => row(app, true))}
        </Table>
      )}
      {current.length > 0 ? (
        <section aria-label="Up to date" className="flex flex-col gap-2">
          <h2 className="text-[13px] font-semibold text-[var(--ink-2)]">Up to date</h2>
          <Table framed label="Apps that are up to date" columns={columns} headers={headers} minWidth={mobile ? 0 : 900} hideHeader={mobile}>
            {current.map((app) => row(app, false))}
          </Table>
        </section>
      ) : null}
      {target && targetState ? <ReviewUpdateDialog slug={target.slug} name={target.name} state={targetState} onClose={() => setReviewing(null)} /> : null}
      {quickTarget && quickState ? (
        <ConfirmDialog
          title={`Update ${quickTarget.name}`}
          actionLabel="Update now"
          onConfirm={async () => {
            void useUpdatesStore.getState().start(quickTarget.slug);
            return null;
          }}
          onClose={() => setQuick(null)}
        >
          <p data-testid="quick-update-changes">{changes(quickState)}</p>
          <p data-testid="quick-update-backup">
            {destinations === undefined
              ? 'Checking for a backup destination…'
              : destinations.length > 0
                ? `Yard saves a restore point to ${destinations[0]?.name ?? 'your backup destination'} first. If that backup fails, the app is not updated.`
                : 'No backup destination is set up, so nothing is saved first.'}{' '}
            An app that does not come up healthy goes back to its old images by itself.
          </p>
        </ConfirmDialog>
      ) : null}
      {updatingAll ? (
        <ConfirmDialog
          title="Update all"
          actionLabel={`Update ${pending.length} ${pending.length === 1 ? 'app' : 'apps'}`}
          onConfirm={async () => {
            // The run goes on after the dialog closes; each row shows its turn.
            void useUpdatesStore.getState().updateAll(pending.map((a) => a.slug));
            return null;
          }}
          onClose={() => setUpdatingAll(false)}
        >
          <p>Yard updates these apps one after the other, in this order, and stops at the first one that does not come up healthy. The others are then left as they are.</p>
          <ol className="list-decimal pl-5" aria-label="Apps to update, in order" data-testid="update-all-order">
            {pending.map((app) => (
              <li key={app.slug}>
                <b className="font-semibold">{app.name}</b>
                {states[app.slug] ? <span className="block font-mono text-[12px] text-[var(--ink-2)]">{changes(states[app.slug] as UpdateState)}</span> : null}
              </li>
            ))}
          </ol>
          <p data-testid="update-all-backup">
            {destinations === undefined
              ? 'Checking for a backup destination…'
              : destinations.length > 0
                ? `Before each app changes, Yard saves a restore point of it to ${destinations[0]?.name ?? 'your backup destination'}. If that backup fails, the app is not updated.`
                : 'No backup destination is set up, so nothing is saved before an app changes. Set one up in Backups first if you want a restore point.'}{' '}
            An app that does not come up healthy goes back to its old images by itself.
          </p>
        </ConfirmDialog>
      ) : null}
    </Page>
  );
}
