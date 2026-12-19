/**
 * @file HistoryPage.tsx
 * @description History (pane entry "History"): every run of every backup, newest first, with when, which backup and destination, how it ended and how much changed. A run opens in the side panel (?open=<run id>) with its times, size, restore points, what each source added and, if it failed, the reason in words, and its log. It follows the realtime `backups` topic.
 * Used by: the /backups/history route.
 */
import { useEffect, useMemo } from 'react';
import type { RunView } from '@/api';
import { Clock, Database, Folder, HardDrive, RotateCcw } from '@/icons/chrome';
import { formatDuration, healthStatus, optionOfSource } from '@/lib/backupText';
import { formatBytes, formatDateTime } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { useTopic } from '@/lib/useTopic';
import { PanelContent } from '@frameer/shell/StageParts';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore, type BackupEvent } from '@/stores/backupsStore';
import { Card } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { RowMenu } from '@/ui/RowMenu';
import { StatusChip } from '@/ui/StatusChip';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { useBackupDialogs } from './useBackupDialogs';

const TRIGGER = { schedule: 'On schedule', manual: 'Run by you', 'catch-up': 'Catching up a missed run', 'pre-update': 'Before an update' } as const;

export function HistoryPage() {
  const overview = useBackupsStore((s) => s.overview);
  const runsByJob = useBackupsStore((s) => s.runs);
  const error = useBackupsStore((s) => s.error);
  const apps = useAppsStore((s) => s.list?.apps);
  const { id: open, select, clear } = useSelectedRow();

  const jobs = useMemo(() => overview?.jobs ?? [], [overview]);
  const destinations = overview?.destinations ?? [];
  const dialogs = useBackupDialogs(destinations);

  useEffect(() => {
    void useBackupsStore.getState().load();
    void useAppsStore.getState().loadList();
  }, []);
  // The history of every backup is read once the list of backups is known; the topic keeps each one current.
  useEffect(() => {
    for (const job of jobs) void useBackupsStore.getState().loadRuns(job.id);
  }, [jobs.map((j) => j.id).join(',')]); // eslint-disable-line react-hooks/exhaustive-deps -- only a different set of backups needs reading again
  useTopic<BackupEvent>('backups', (event) => useBackupsStore.getState().applyEvent(event));

  const appNames = useMemo(() => Object.fromEntries((apps ?? []).map((a) => [a.slug, a.name])), [apps]);
  const jobName = (id: string) => jobs.find((j) => j.id === id)?.name ?? 'a deleted backup';
  const destName = (id: string) => destinations.find((d) => d.id === id)?.name ?? 'a removed destination';
  const runs = useMemo(() => Object.values(runsByJob).flatMap((list) => list ?? []).sort((a, b) => b.startedAt.localeCompare(a.startedAt)), [runsByJob]);
  const loading = jobs.some((j) => runsByJob[j.id] === undefined);
  // The table is drawn once every backup's runs are in (one block of the size it will have), so it does not grow row by row.
  const waiting = !error && (!overview || loading);
  const current = open ? runs.find((r) => r.id === open) : undefined;

  const label = (run: RunView) => `${jobName(run.job)} · ${formatDateTime(run.startedAt)}`;

  return (
    <Page testId="history-page">
      <PageHeader title="History" sub="Every run of every backup, newest first." />
      <ErrorLine message={error} />
      {overview && jobs.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">No backup exists yet, so there is no history.</p> : null}
      {jobs.length > 0 && !loading && runs.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">No backup has run yet.</p> : null}
      {waiting ? <PageSkeleton rows={[Math.min(720, 40 + 58 * 8)]} label="Reading the history…" /> : null}
      {!waiting && runs.length > 0 ? (
        <Card label="Runs" className="gap-0 py-1">
          <Table columns="minmax(150px,1.1fr) minmax(130px,1fr) minmax(110px,1fr) 130px 150px 44px" headers={['When', 'Backup', 'Destination', 'Result', 'Changed', '']} label="Backup runs" minWidth={720}>
            {runs.map((run) => (
              <Row key={run.id} selected={open === run.id} onOpen={() => select(run.id)} testId={`run-${run.id}`}>
                <NameCell title={formatDateTime(run.startedAt)} meta={TRIGGER[run.trigger]} onOpen={() => select(run.id)} />
                <Cell className="truncate">{jobName(run.job)}</Cell>
                <Cell className="truncate text-[var(--ink-2)]">{run.destination ? destName(run.destination) : '—'}</Cell>
                <Cell>
                  <StatusChip status={healthStatus(run.status)} />
                </Cell>
                <Cell className="text-[var(--ink-2)]">{run.status === 'succeeded' || run.status === 'warning' ? `${formatBytes(run.changedBytes)} in ${formatDuration(run.duration)}` : '—'}</Cell>
                <Cell>
                  <RowMenu
                    label={`Run of ${label(run)} actions`}
                    items={[
                      { label: 'Open', onSelect: () => select(run.id) },
                      { label: 'Log', onSelect: () => dialogs.runLog(`Log · ${label(run)}`, run.jobId), disabled: !run.jobId },
                    ]}
                  />
                </Cell>
              </Row>
            ))}
          </Table>
        </Card>
      ) : null}

      {current ? (
        <PanelContent title={label(current)}>
          <div className="flex flex-col gap-4 p-[18px]" data-testid="run-panel">
            <div className="flex flex-col gap-1.5">
              <StatusChip status={healthStatus(current.status)} />
              {current.error ? (
                <p className="text-[13px] font-medium" style={{ color: 'var(--hue-red-ink)' }}>
                  {current.error}
                </p>
              ) : null}
            </div>
            <PanelSection title="Run">
              <Property icon={Database} label="Backup">
                {jobName(current.job)}
              </Property>
              <Property icon={HardDrive} label="Destination">
                {current.destination ? destName(current.destination) : '—'}
              </Property>
              <Property icon={RotateCcw} label="Started by">
                {TRIGGER[current.trigger]}
              </Property>
              <Property icon={Clock} label="Started">
                {formatDateTime(current.startedAt)}
              </Property>
              {current.finishedAt ? (
                <Property icon={Clock} label="Took">
                  {formatDuration(current.duration)}
                </Property>
              ) : null}
            </PanelSection>
            {current.status === 'succeeded' || current.status === 'warning' ? (
              <PanelSection title="What it stored">
                <Property icon={Database} label="Changed">
                  {formatBytes(current.changedBytes)}
                </Property>
                <Property icon={Database} label="Total">
                  {formatBytes(current.totalBytes)}
                </Property>
                <Property icon={Clock} label="Restore points">
                  {current.restorePoints}
                </Property>
              </PanelSection>
            ) : null}
            {current.snapshots.length > 0 ? (
              <PanelSection title="By source">
                {current.snapshots.map((snapshot) => (
                  <Property key={snapshot.id} icon={Folder} label={optionOfSource(snapshot.source, appNames).label}>
                    {formatBytes(snapshot.added)} added
                  </Property>
                ))}
              </PanelSection>
            ) : (
              <PanelNote>This run has no restore points of its own.</PanelNote>
            )}
            <div className="flex flex-wrap gap-2">
              <button type="button" className={OUTLINE_BUTTON} onClick={() => dialogs.runLog(`Log · ${label(current)}`, current.jobId)} disabled={!current.jobId}>
                Log
              </button>
              <button type="button" className={OUTLINE_BUTTON} onClick={clear}>
                Close
              </button>
            </div>
          </div>
        </PanelContent>
      ) : null}
      {dialogs.dialogs}
    </Page>
  );
}
