/**
 * @file BackupsCard.tsx
 * @description The Backups card of the Overview: the three places picture above (a picture that stays), then each backup with a status word per destination (the place, the time, and why when it failed), Retry only where one failed, and at the end the places in no backup with Review. A failing backup comes first. Without any backup it says nothing is backed up and links to the Backups page.
 * Used by: OverviewPage.
 */
import { useEffect } from 'react';
import type { BackupJob, JobDestinationStatus } from '@/api';
import { AlertTriangle } from '@/icons/chrome';
import { PlacesStrip } from '@/pictures/backups';
import { EmptyScene } from '@/pictures/empty';
import { formatBytes, formatWhen } from '@/lib/format';
import { AppLink } from '@frameer/shell/AppLink';
import { StatusWord, type StatusTone } from '@frameer/components/ui/StatusWord';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { Card, CardHeader } from '@/ui/Card';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { orderedJobs, placesNotBackedUp, uncoveredItems, uncoveredSentence } from '@/lib/backupText';

function placeTone(d: JobDestinationStatus): StatusTone {
  if (d.waiting) return 'quiet';
  const status = d.last?.status;
  if (status === 'failed') return 'bad';
  if (status === 'warning') return 'warn';
  if (status === 'succeeded') return 'ok';
  return 'quiet';
}

/** "backup-usb · 02:06", or just the place when it failed (the sentence follows below it). */
function placeText(d: JobDestinationStatus): string {
  if (d.waiting) return `${d.name} · waiting for the disk`;
  const last = d.last;
  if (!last) return `${d.name} · not run yet`;
  if (last.status === 'failed' || last.status === 'warning') return `${d.name} · ${last.status === 'failed' ? 'failed' : 'warning'}`;
  if (last.status === 'running') return `${d.name} · running`;
  return `${d.name} · ${formatWhen(last.startedAt)}`;
}

function newBytes(job: BackupJob): number {
  return Math.max(0, ...job.status.destinations.map((d) => (d.last?.status === 'succeeded' ? d.last.changedBytes : 0)));
}

function JobRow({ job }: { job: BackupJob }) {
  const failed = job.status.destinations.filter((d) => d.last?.status === 'failed').map((d) => d.destination);
  const changed = newBytes(job);
  return (
    <li className="flex flex-col gap-1.5 border-t border-[var(--line)] pt-3 first:border-t-0 first:pt-0">
      <div className="flex min-w-0 items-center gap-3">
        <AppLink
          href={`/backups?open=${encodeURIComponent(job.id)}`}
          className="min-w-0 flex-1 truncate rounded-sm text-[13.5px] font-[650] text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
        >
          {job.name}
        </AppLink>
        {failed.length > 0 ? (
          <button type="button" className={`${OUTLINE_BUTTON} h-7`} aria-label={`Retry ${job.name}`} onClick={() => void useBackupsStore.getState().runNow(job.id, failed)}>
            Retry
          </button>
        ) : changed > 0 ? (
          <span className="text-[12.5px] tabular-nums text-[var(--ink-2)]">{formatBytes(changed)} new</span>
        ) : null}
      </div>
      <div className="flex flex-col gap-1">
        {job.status.destinations.length === 0 ? <StatusWord tone="quiet">No destination</StatusWord> : null}
        {job.status.destinations.map((d) => (
          <div key={d.destination} className="flex min-w-0 flex-col gap-0.5">
            <StatusWord tone={placeTone(d)}>{placeText(d)}</StatusWord>
            {d.last && (d.last.status === 'failed' || d.last.status === 'warning') && d.last.error ? <p className="pl-[17px] text-xs text-[var(--ink-2)]">{d.last.error}</p> : null}
          </div>
        ))}
      </div>
    </li>
  );
}

export function BackupsCard() {
  const overview = useBackupsStore((s) => s.overview);
  const coverage = useBackupsStore((s) => s.coverage);
  const error = useBackupsStore((s) => s.error);
  const apps = useAppsStore((s) => s.list?.apps);
  // The box light goes off only when apps are listed and none runs.
  const appsRunning = apps ? apps.some((a) => a.state === 'running') : true;
  useEffect(() => {
    void useBackupsStore.getState().load();
    void useBackupsStore.getState().loadCoverage();
  }, []);

  const jobs = overview ? orderedJobs(overview.jobs).slice(0, 4) : [];
  const uncovered = coverage ? uncoveredItems(coverage.items) : [];
  const count = coverage ? uncovered.length : (overview?.uncovered ?? 0);
  return (
    <Card label="Backups">
      <CardHeader title="Backups" link={{ href: '/backups', label: 'Backups' }} />
      {!overview ? (
        <EmptyState kind="recent" size="compact">
          {error ?? 'Reading the backups…'}
        </EmptyState>
      ) : overview.destinations.length === 0 ? (
        <EmptyScene scene="backups">
          <EmptyState
            kind="recent"
            size="compact"
            title="Nothing is backed up"
            action={
              <AppLink href="/backups" className={CORAL_BUTTON}>
                Set up backups
              </AppLink>
            }
          >
            Choose where backups go and Yard keeps copies of your apps and its own settings.
          </EmptyState>
        </EmptyScene>
      ) : (
        <>
          <PlacesStrip overview={overview} appsRunning={appsRunning} heightClass="h-16" compact />
          <ul className="flex flex-col gap-3">
            {jobs.map((job) => (
              <JobRow key={job.id} job={job} />
            ))}
          </ul>
          {count > 0 ? (
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-xl bg-[var(--paper-2)] px-3.5 py-2.5 text-[13px] text-[var(--ink)]" data-testid="uncovered-line">
              <AlertTriangle className="h-4 w-4 flex-shrink-0 text-[var(--hue-orange-ink)]" aria-hidden="true" />
              <span className="min-w-0 flex-1">{uncovered.length > 0 ? uncoveredSentence(uncovered) : `${placesNotBackedUp(count)}.`}</span>
              <AppLink
                href="/backups"
                className="flex-shrink-0 rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
              >
                Review
              </AppLink>
            </div>
          ) : null}
        </>
      )}
    </Card>
  );
}
