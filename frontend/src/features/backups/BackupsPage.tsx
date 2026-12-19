/**
 * @file BackupsPage.tsx
 * @description Backups: the backups with their last run and plain-words problems, what no backup covers, the destinations, integrity checks and the recovery key. A backup opens in the side panel (?open=<id>) with its details and actions, a destination in its own (?dest=<id>), and Restore (?restore=<id>) in the restore panel. Without a destination the page starts with adding one. It follows the realtime `backups` topic and reloads what a message names, so there is no polling. The head shows the three places a copy lives and, while a run goes or after a failure, the van’s trip.
 * Used by: the /backups route.
 */
import { useEffect, useMemo, useState } from 'react';
import type { BackupJob, Destination } from '@/api';
import { Plus } from '@/icons/chrome';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { PanelContent } from '@frameer/shell/StageParts';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore, type BackupEvent } from '@/stores/backupsStore';
import { Banner, CORAL_BUTTON, OUTLINE_BUTTON, TOOL_BUTTON } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';
import { useSettled } from '@/ui/useSettled';
import { formatBytes, formatDateTime } from '@/lib/format';
import { useTopic } from '@/lib/useTopic';
import { useStorageMap } from '@/lib/useStorageMap';
import { CoverageBanner } from './CoverageBanner';
import { DeleteDestinationDialog } from './DeleteDestinationDialog';
import { DeleteJobDialog } from './DeleteJobDialog';
import { DestinationCard } from './DestinationCard';
import { DestinationPanel } from './DestinationPanel';
import { draftOf, inputOf } from './jobForm';
import { JobPanel } from './JobPanel';
import { JobCard } from './JobCard';
import { RecoveryKeyCard } from './RecoveryKeyCard';
import { RestorePanel } from './RestorePanel';
import { RestoreStrip } from './RestoreStrip';
import { useBackupDialogs } from './useBackupDialogs';
import { EmptyScene } from '@/pictures/empty';
import { PlacesStrip, TripStrip } from '@/pictures/backups';
import { useIsMobile } from '@frameer/shell/useShellMode';

function summary(jobs: readonly BackupJob[], destinations: readonly Destination[]): string {
  const successes = jobs
    .flatMap((j) => j.status.destinations.map((d) => d.lastSuccess?.finishedAt ?? ''))
    .filter(Boolean)
    .sort();
  const last = successes[successes.length - 1];
  const stored = destinations.reduce((sum, d) => sum + (d.usage?.bytes ?? 0), 0);
  return [`${jobs.length} ${jobs.length === 1 ? 'backup' : 'backups'}`, last ? `last success ${formatDateTime(last)}` : 'no successful run yet', stored > 0 ? `${formatBytes(stored)} stored` : '']
    .filter(Boolean)
    .join(' · ');
}

export function BackupsPage() {
  const overview = useBackupsStore((s) => s.overview);
  const coverage = useBackupsStore((s) => s.coverage);
  const error = useBackupsStore((s) => s.error);
  const apps = useAppsStore((s) => s.list?.apps);
  const job = useSelectedRow('open');
  const dest = useSelectedRow('dest');
  const restore = useSelectedRow('restore');
  const [deletingJob, setDeletingJob] = useState<BackupJob | null>(null);
  const [removingDest, setRemovingDest] = useState<Destination | null>(null);

  useEffect(() => {
    void useBackupsStore.getState().load();
    void useBackupsStore.getState().loadCoverage();
    void useAppsStore.getState().loadList();
  }, []);
  useTopic<BackupEvent>('backups', (event) => useBackupsStore.getState().applyEvent(event));

  const appNames = useMemo(() => Object.fromEntries((apps ?? []).map((a) => [a.slug, a.name])), [apps]);
  const destinations = overview?.destinations ?? [];
  const jobs = useMemo(() => overview?.jobs ?? [], [overview]);
  const dialogs = useBackupDialogs(destinations);
  const mobile = useIsMobile();
  const settled = useSettled(Boolean(overview && coverage && apps) || Boolean(error));
  const { map } = useStorageMap();
  const places = useMemo(() => jobs.flatMap((j) => j.status.destinations), [jobs]);
  const appsRunning = apps ? apps.some((a) => a.state === 'running') : true;
  const openJob = jobs.find((j) => j.id === job.id);
  const openDestination = destinations.find((d) => d.id === dest.id);
  const restoreJob = jobs.find((j) => j.id === restore.id);

  // One panel at a time: choosing a row closes whatever the other selections held.
  const chooseJob = (id: string) => {
    dest.clear();
    restore.clear();
    job.select(id);
  };
  const chooseDestination = (id: string) => {
    job.clear();
    restore.clear();
    dest.select(id);
  };
  const chooseRestore = (id: string) => {
    job.clear();
    dest.clear();
    restore.select(id);
  };
  const stop = async (target: BackupJob) => {
    if (target.status.jobId) await useBackupsStore.getState().stopRun(target.status.jobId);
  };
  const toggle = async (target: BackupJob) => {
    await useBackupsStore.getState().saveJob(inputOf({ ...draftOf(target), enabled: !target.enabled }), target.id);
  };

  return (
    <Page testId="backups">
      <PageHeader
        title="Backups"
        sub={overview ? summary(jobs, destinations) : 'Reading the backups…'}
        actions={
          <>
            <button type="button" className={OUTLINE_BUTTON} onClick={dialogs.newDestination}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              Add destination
            </button>
            <button type="button" className={CORAL_BUTTON} onClick={() => dialogs.newJob()} disabled={destinations.length === 0}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              New backup
            </button>
          </>
        }
      />
      <ErrorLine message={error} />
      {!settled ? <PageSkeleton rows={mobile ? [136, 168, 320, 320] : [128, 320, 320, 320]} label="Reading the backups…" /> : null}
      {settled && overview?.pendingRestore ? (
        <Banner tone="info" label="Restore waiting" icon={<Plus className="h-4 w-4" aria-hidden="true" />} title="A restore of Yard’s settings is waiting">
          Yard applies it the next time it starts.
        </Banner>
      ) : null}

      {settled && overview && destinations.length === 0 ? (
        <EmptyScene scene="backups">
          <EmptyState
            kind="folder"
            title="Nothing is backed up yet"
            action={
              <button type="button" className={CORAL_BUTTON} onClick={dialogs.newDestination}>
                Add a destination
              </button>
            }
          >
            Choose where backups go: a USB disk, a folder, S3-compatible storage, an SFTP server or Azure Blob Storage. Yard then also backs up its own settings, enough to rebuild this box.
          </EmptyState>
        </EmptyScene>
      ) : null}

      {settled && overview && destinations.length > 0 ? (
        <div className="flex flex-col gap-2" data-testid="backups-head">
          <PlacesStrip overview={overview} appsRunning={appsRunning} heightClass={mobile ? 'h-[80px]' : 'h-[88px]'} />
          <TripStrip overview={overview} className={`w-full ${mobile ? 'h-[72px]' : 'h-[84px]'}`} />
        </div>
      ) : null}

      {settled && jobs.length > 0 ? (
        <ul aria-label="Backups" className="m-0 flex list-none flex-col gap-4 p-0">
          {jobs.map((j) => (
            <JobCard
              key={j.id}
              job={j}
              destinations={destinations}
              apps={apps ?? []}
              appNames={appNames}
              map={map}
              running={dialogs.started.includes(j.id)}
              selected={j.id === job.id || j.id === restore.id}
              onOpen={() => chooseJob(j.id)}
              onRun={() => void dialogs.run(j)}
              onStop={() => void stop(j)}
              onRetry={(destination, name) => void dialogs.retry(j, destination, name)}
              onLog={() => dialogs.log(j)}
              onRestore={() => chooseRestore(j.id)}
              onEdit={() => dialogs.editJob(j)}
              onToggle={() => void toggle(j)}
              onDelete={() => setDeletingJob(j)}
            />
          ))}
        </ul>
      ) : null}

      {settled && overview && destinations.length > 0 ? <RestoreStrip jobs={jobs} onRestore={chooseRestore} /> : null}

      {settled && coverage ? <CoverageBanner items={coverage.items} apps={apps ?? []} onAdd={(appsToAdd, folders) => dialogs.newJob({ apps: appsToAdd, folders })} /> : null}

      {settled && overview && destinations.length > 0 ? (
        <section aria-label="Destinations" className="flex flex-col gap-3">
          <div className="flex items-center gap-2.5 pt-2">
            <h2 className="text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">Destinations</h2>
            <span className="text-[12.5px] text-[var(--ink-2)]">Where backups are kept</span>
            <span className="flex-1" />
            <button type="button" className={TOOL_BUTTON} aria-label="Add a destination" onClick={dialogs.newDestination}>
              <Plus className="h-4 w-4" aria-hidden="true" />
            </button>
          </div>
          <div className="grid items-start gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,300px),1fr))]">
            {destinations.map((d) => (
              <DestinationCard
                key={d.id}
                destination={d}
                places={places}
                selected={d.id === dest.id}
                onOpen={() => chooseDestination(d.id)}
                onEdit={() => dialogs.editDestination(d)}
                onCheck={() => void dialogs.check(d)}
                onRemove={() => setRemovingDest(d)}
              />
            ))}
            <RecoveryKeyCard info={overview.recoveryKey} />
          </div>
        </section>
      ) : null}

      {restoreJob ? (
        <PanelContent title={`Restore · ${restoreJob.name}`} wide>
          <RestorePanel key={restoreJob.id} job={restoreJob} jobs={jobs} destinations={destinations} appNames={appNames} />
        </PanelContent>
      ) : openDestination ? (
        <PanelContent title={openDestination.name}>
          <DestinationPanel
            key={openDestination.id}
            destination={openDestination}
            jobs={jobs}
            onEdit={() => dialogs.editDestination(openDestination)}
            onCheck={() => void dialogs.check(openDestination)}
            onGone={dest.clear}
          />
        </PanelContent>
      ) : openJob ? (
        <PanelContent title={openJob.name}>
          <JobPanel
            key={openJob.id}
            job={openJob}
            destinations={destinations}
            appNames={appNames}
            running={dialogs.started.includes(openJob.id)}
            onRun={() => void dialogs.run(openJob)}
            onStop={() => void stop(openJob)}
            onLog={() => dialogs.log(openJob)}
            onRestore={() => chooseRestore(openJob.id)}
            onEdit={() => dialogs.editJob(openJob)}
            onGone={job.clear}
          />
        </PanelContent>
      ) : null}

      {deletingJob ? <DeleteJobDialog job={deletingJob} onClose={() => setDeletingJob(null)} onDeleted={() => (job.id === deletingJob.id ? job.clear() : undefined)} /> : null}
      {removingDest ? (
        <DeleteDestinationDialog destination={removingDest} jobs={jobs} onClose={() => setRemovingDest(null)} onDeleted={() => (dest.id === removingDest.id ? dest.clear() : undefined)} />
      ) : null}
      {dialogs.dialogs}
    </Page>
  );
}
