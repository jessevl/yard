/**
 * @file DisksPage.tsx
 * @description The Disks screen (Usage folds into it): a banner for each new disk with Set up and Not now, the hero card "This server" (size, free, the shelf of jars, one bar, where new things go), then "App data and files" and "Backups" as a card per disk (recorded disks that are not attached too), the disks the person chose to ignore, and a missing-smartmontools notice. Selecting a disk, a part or a move fills the side panel. It follows the `disks` topic while open.
 * Used by: the /storage route.
 */
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import type { Disk, DiskList } from '@/api';
import { Loader2, Plus, RotateCcw } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useJob } from '@/lib/useJob';
import { movesOnDisk, moveRowId, moveWhat } from '@/lib/moveText';
import { useMoves } from '@/lib/useMoves';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { partId } from '@/lib/storageMapText';
import { useSettled } from '@/ui/useSettled';
import { useStorageMap } from '@/lib/useStorageMap';
import { useTopic } from '@/lib/useTopic';
import { PanelContent } from '@frameer/shell/StageParts';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useDisksStore } from '@/stores/disksStore';
import { Banner, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { releaseLine } from '@/lib/releaseText';
import { backupHold } from './diskGroups';
import { DiskCard } from './DiskCard';
import { DiskPanel } from './DiskPanel';
import { MovePanel } from './MovePanel';
import { PartPanel } from './PartPanel';
import { ServerHero } from './ServerHero';
import { diskTitle } from './diskText';
import { SetupDialog } from './SetupDialog';

function SmartInstall() {
  const install = useDisksStore((s) => s.installSmart);
  const load = useDisksStore((s) => s.load);
  const [jobId, setJobId] = useState<string | null>(null);
  const { job } = useJob(jobId);
  const running = jobId !== null && job?.status !== 'succeeded' && job?.status !== 'failed' && job?.status !== 'cancelled';
  useEffect(() => {
    if (job?.status === 'succeeded') void load();
  }, [job?.status, load]);
  return (
    <Banner
      tone="info"
      label="Disk health"
      icon={<RotateCcw className="h-4 w-4" aria-hidden="true" />}
      title="Disk health needs smartmontools"
      action={
        <button type="button" className={OUTLINE_BUTTON} disabled={running} onClick={() => void install().then(setJobId)}>
          {running ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
          {running ? 'Installing…' : 'Install it'}
        </button>
      }
    >
      {job?.status === 'failed' ? `The install failed: ${job.error}` : 'Yard reads each disk’s SMART values with smartctl, which this server does not have yet. Yard installs it from the system’s own package sources.'}
    </Banner>
  );
}

function NewDiskBanner({ disk, onSetup }: { disk: Disk; onSetup: () => void }) {
  const ignore = useDisksStore((s) => s.ignore);
  const what = `${disk.model || 'Disk'}, ${formatBytes(disk.size)}`;
  return (
    <Banner
      tone="info"
      label={`New disk ${what}`}
      icon={<Plus className="h-4 w-4" aria-hidden="true" />}
      title={`New disk found: ${what}`}
      action={
        <span className="flex gap-2">
          <button type="button" className={OUTLINE_BUTTON} onClick={() => void ignore(disk.serial, true)}>
            Not now
          </button>
          <button type="button" className={CORAL_BUTTON} onClick={onSetup}>
            Set up disk
          </button>
        </span>
      }
    >
      {disk.release?.blocker
        ? disk.release.blocker
        : disk.release && disk.release.arrays.length + disk.release.groups.length > 0
          ? releaseLine(disk.release)
          : disk.hasData
        ? `It already holds ${disk.partitions.length ? disk.partitions.map((p) => p.fs).join(', ') : 'a partition table'}. Yard can use what is on it or erase it.`
        : 'Empty and unformatted. Yard can format it so apps and shares can use it.'}
    </Banner>
  );
}

function SectionHead({ title, count, action }: { title: string; count: string; action?: ReactNode }) {
  return (
    <div className="flex items-center gap-2.5 pt-2">
      <h2 className="text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">{title}</h2>
      <span className="text-[12.5px] text-[var(--ink-2)]">{count}</span>
      <span className="flex-1" />
      {action}
    </div>
  );
}

const plural = (n: number) => `${n} ${n === 1 ? 'disk' : 'disks'}`;

export function DisksPage() {
  const { list, error, actionError, load, rescan, apply, useErrors, useNotes, setUse } = useDisksStore();
  const { map, error: mapError } = useStorageMap();
  const moves = useMoves();
  const backups = useBackupsStore((s) => s.overview);
  const coverage = useBackupsStore((s) => s.coverage);
  const { id: selected, select, clear } = useSelectedRow();
  const [setting, setSetting] = useState<string | null>(null);
  const [scanning, setScanning] = useState(false);
  const settled = useSettled(Boolean(list && (map || mapError)) || Boolean(error));

  useEffect(() => {
    void load();
    void useBackupsStore.getState().load();
    void useBackupsStore.getState().loadCoverage();
    if (!useAppsStore.getState().list) void useAppsStore.getState().loadList();
  }, [load]);
  useTopic<{ disks: Disk[]; summary: DiskList['summary'] }>('disks', apply);

  const disks = useMemo(() => list?.disks ?? [], [list]);
  const fresh = useMemo(() => disks.filter((d) => d.new), [disks]);
  const known = useMemo(() => disks.filter((d) => !d.new && d.role !== 'ignored'), [disks]);
  const withApps = known.filter((d) => d.role !== 'backup');
  const forBackups = known.filter((d) => d.role === 'backup');
  const ignored = useMemo(() => disks.filter((d) => d.role === 'ignored'), [disks]);
  const current = disks.find((d) => d.serial === selected) ?? null;
  const part = (map?.disks ?? []).flatMap((d) => d.parts.map((p) => ({ disk: d, part: p }))).find((x) => partId(x.disk.serial, x.part) === selected) ?? null;
  const currentMove = moves?.find((m) => moveRowId(m.id) === selected) ?? null;
  const toSetUp = disks.find((d) => d.serial === setting) ?? null;
  const toggle = (id: string) => (id === selected ? clear() : select(id));
  const check = () => {
    setScanning(true);
    void rescan().finally(() => setScanning(false));
  };

  const card = (disk: Disk) => (
    <DiskCard
      key={disk.serial}
      disk={disk}
      selected={disk.serial === selected}
      onSelect={() => toggle(disk.serial)}
      map={map?.disks.find((d) => d.serial === disk.serial)}
      selectedPart={selected}
      onSelectPart={toggle}
      onUse={(use) => void setUse(disk.serial, use)}
      useError={useErrors[disk.serial]}
      useNote={useNotes[disk.serial]}
      moves={movesOnDisk(moves, disk.serial)}
      held={disk.role === 'backup' ? backupHold([disk.serial], backups) : null}
    />
  );

  return (
    <Page testId="disks-page">
      <PageHeader
        title="Disks"
        sub="Each disk is for app data, files or backups. Yard puts new things where they belong."
        actions={
          <button type="button" className={OUTLINE_BUTTON} disabled={scanning} onClick={check}>
            {scanning ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : <RotateCcw className="h-4 w-4" aria-hidden="true" />}
            Check disks
          </button>
        }
      />
      <ErrorLine message={error ?? actionError} />
      {settled && list?.smartMissing ? <SmartInstall /> : null}
      {settled && fresh.map((disk) => (
        <NewDiskBanner key={disk.serial} disk={disk} onSetup={() => setSetting(disk.serial)} />
      ))}
      {!settled || !list ? (
        <PageSkeleton rows={[435, 44, 211, 337]} label="Reading the disks…" />
      ) : known.length === 0 && fresh.length === 0 ? (
        <EmptyState kind="folder" title="No disks found">
          Yard found no disks it can manage on this server.
        </EmptyState>
      ) : (
        <>
          <ServerHero disks={disks} map={map} backups={backups} uncovered={coverage?.uncovered ?? null} checkedAt={list.checkedAt} selected={selected} onSelect={toggle} onSetup={setSetting} />
          {withApps.length > 0 || fresh.length > 0 ? (
            <SectionHead
              title="App data and files"
              count={plural(withApps.length)}
              action={
                <button
                  type="button"
                  aria-label="Set up a disk"
                  title={fresh[0] ? 'Set up the new disk' : 'Look for a new disk'}
                  onClick={() => (fresh[0] ? setSetting(fresh[0].serial) : check())}
                  className="grid h-9 w-9 place-items-center rounded-full border border-[var(--line-2)] bg-[var(--paper)] text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
                >
                  <Plus className="h-[18px] w-[18px]" aria-hidden="true" />
                </button>
              }
            />
          ) : null}
          {withApps.map(card)}
          {forBackups.length > 0 ? <SectionHead title="Backups" count={plural(forBackups.length)} /> : null}
          {forBackups.map(card)}
        </>
      )}
      {ignored.length > 0 ? (
        <section aria-label="Ignored disks" className="flex flex-col gap-1.5">
          <h2 className="text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">Ignored</h2>
          {ignored.map((disk) => (
            <div key={disk.serial} className="flex items-center gap-3 rounded-[var(--radius-tree)] border border-[var(--line)] px-3 py-2 text-[13px]">
              <span className="min-w-0 flex-1 truncate">
                {diskTitle(disk)} <span className="text-[var(--ink-2)]">· {formatBytes(disk.size)}</span>
              </span>
              <button type="button" className={OUTLINE_BUTTON} onClick={() => void useDisksStore.getState().ignore(disk.serial, false)}>
                Stop ignoring
              </button>
            </div>
          ))}
        </section>
      ) : null}
      {current ? (
        <PanelContent title={diskTitle(current)}>
          <DiskPanel disk={current} mapDisk={map?.disks.find((d) => d.serial === current.serial)} onSetup={() => setSetting(current.serial)} />
        </PanelContent>
      ) : currentMove ? (
        <PanelContent title={moveWhat(currentMove)}>
          <MovePanel move={currentMove} />
        </PanelContent>
      ) : part ? (
        <PanelContent title={part.part.label}>
          <PartPanel part={part.part} disk={part.disk} />
        </PanelContent>
      ) : null}
      {toSetUp ? <SetupDialog disk={toSetUp} all={disks} onClose={() => setSetting(null)} /> : null}
    </Page>
  );
}
