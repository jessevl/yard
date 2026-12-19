/**
 * @file DestinationPanel.tsx
 * @description The side panel of one destination: where it is and whether it can be reached, how much is stored in how many restore points, the last integrity check, which backups write to it, with Test, Start again when its backups were deleted outside Yard, Check now, Change, Restore from here and Remove. Removing asks for the destination's name and says the stored backups stay.
 * Used by: the Backups and Destinations pages, through the shell's side panel slot.
 */
import { useEffect, useState } from 'react';
import type { BackupJob, Destination } from '@/api';
import { Check, Clock, Database, HardDrive, Lock } from '@/icons/chrome';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { checkFailed, checkText, reachStatus } from '@/lib/backupText';
import { formatBytes } from '@/lib/format';
import { useBackupsStore } from '@/stores/backupsStore';
import { CORAL_BUTTON, DANGER_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { Sparkline } from '@/ui/Sparkline';
import { StatusChip } from '@/ui/StatusChip';
import { AppLink } from '@frameer/shell/AppLink';
import { DeleteDestinationDialog } from './DeleteDestinationDialog';
import { StartAgain } from './StartAgain';

const KIND = { usb: 'USB disk', local: 'Folder on this server', s3: 'S3-compatible storage', sftp: 'SFTP server', azure: 'Azure Blob Storage' } as const;

interface Props {
  destination: Destination;
  jobs: readonly BackupJob[];
  onEdit: () => void;
  onCheck: () => void;
  /** The destination is gone: close the panel. */
  onGone: () => void;
}

export function DestinationPanel({ destination: d, jobs, onEdit, onCheck, onGone }: Props) {
  const [removing, setRemoving] = useState(false);
  const using = jobs.filter((job) => job.destinations.includes(d.id));
  const points = useBackupsStore((s) => s.history[d.id]);
  const loadHistory = useBackupsStore((s) => s.loadHistory);
  const usedAt = d.usage?.at;
  useEffect(() => {
    void loadHistory(d.id);
  }, [d.id, usedAt, loadHistory]);
  const lastCheckBad = checkFailed(d);

  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="destination-panel">
      <PanelSection title="Where">
        <Property icon={HardDrive} label="Kind">
          {KIND[d.kind]}
        </Property>
        <Property icon={Database} label="Address">
          <span className="font-mono text-xs" title={d.address}>
            {d.address}
          </span>
        </Property>
        <Property icon={Check} label="Reach">
          <StatusChip status={reachStatus(d)} />
        </Property>
        <Property icon={Lock} label="Encryption">
          {d.ownPassword ? 'Its own password' : 'Yard’s recovery key'}
        </Property>
      </PanelSection>
      {d.gone ? <StartAgain destination={d} /> : null}
      {!d.available && d.reason ? <PanelNote>{d.reason}</PanelNote> : null}
      {d.kind === 'usb' && !d.available ? <PanelNote>Plug it in and Yard catches up on missed runs.</PanelNote> : null}

      <PanelSection title="What is stored">
        <Property icon={Database} label="Stored">
          {d.usage ? formatBytes(d.usage.bytes) : 'Nothing yet'}
        </Property>
        <Property icon={Clock} label="Restore points">
          {d.usage ? d.usage.snapshots : 0}
        </Property>
        <Property icon={Check} label="Integrity check">
          {d.lastCheck ? <span style={lastCheckBad ? { color: 'var(--hue-red-ink)' } : undefined}>{checkText(d).replace('last integrity check ', '')}</span> : <StatusWord tone="quiet">Not checked yet</StatusWord>}
        </Property>
        {points && points.length > 1 ? (
          <Sparkline points={points} label={`${d.name} stored size over the last 30 days`} format={formatBytes} tone="ink" />
        ) : (
          <PanelNote>The size over time appears after a few backups.</PanelNote>
        )}
      </PanelSection>

      <PanelSection title="Backups that write here">
        {using.length > 0 ? (
          using.map((job) => (
            <Property key={job.id} icon={Database} label={job.name}>
              {job.enabled ? 'Active' : 'Paused'}
            </Property>
          ))
        ) : (
          <PanelNote>No backup writes here yet.</PanelNote>
        )}
      </PanelSection>

      <div className="flex flex-wrap gap-2">
        <button type="button" className={CORAL_BUTTON} onClick={onCheck} disabled={!d.available}>
          Check now
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={() => void useBackupsStore.getState().testDestination(d.id)}>
          <Check className="h-4 w-4" aria-hidden="true" />
          Test
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={onEdit}>
          Change
        </button>
        <AppLink href={`/backups/restore?open=${encodeURIComponent(`dest:${d.id}`)}`} className={OUTLINE_BUTTON}>
          Restore from here
        </AppLink>
      </div>
      <div>
        <button type="button" className={DANGER_BUTTON} onClick={() => setRemoving(true)}>
          Remove destination
        </button>
      </div>
      {removing ? <DeleteDestinationDialog destination={d} jobs={jobs} onClose={() => setRemoving(false)} onDeleted={onGone} /> : null}
    </div>
  );
}
