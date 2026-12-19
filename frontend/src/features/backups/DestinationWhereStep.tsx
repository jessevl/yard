/**
 * @file DestinationWhereStep.tsx
 * @description The Where step of Add a destination: the kinds as choice cards with a glyph and one line each, and for a disk the backup disks Yard offers for a USB destination as radio cards (jar and SpacePill when the storage map knows the disk). A destination being changed shows its kind as one fixed card, since the kind cannot change. The cards are real radio inputs, so the arrow keys move between them.
 * Used by: DestinationDialog.
 */
import { useId } from 'react';
import type { BackupDisk, DestinationKind, MapDisk } from '@/api';
import { HardDrive } from '@/icons/chrome';
import { friendlyDiskName } from '@/lib/diskName';
import { useStorageMap } from '@/lib/useStorageMap';
import { DiskSpacePill, MapDiskJar } from '@/ui/moves/diskParts';
import { useDiskKind } from '@/ui/moves/diskText';
import { usesText } from '@/ui/moves/moveChoices';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { DESTINATION_ICON, KIND_CHOICES } from './destinationKinds';

const CARD = 'flex min-w-0 items-center gap-3 rounded-2xl border px-3.5 py-3 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-[var(--coral-line)]';
const cardTone = (on: boolean) => (on ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)] hover:bg-[var(--hover)]');

interface Props {
  kind: DestinationKind;
  /** Changing an existing destination: the kind is fixed. */
  editing: boolean;
  diskSerial: string;
  /** The backup disks the server lists, for a disk the storage map does not have. */
  backupDisks: readonly BackupDisk[];
  onKind: (kind: DestinationKind) => void;
  onDisk: (serial: string, label: string) => void;
}

function KindCard({ kind, checked, name, onPick }: { kind: DestinationKind; checked: boolean; name: string; onPick: () => void }) {
  const choice = KIND_CHOICES.find((c) => c.kind === kind);
  const Icon = DESTINATION_ICON[kind];
  return (
    <label className={`${CARD} cursor-pointer ${cardTone(checked)}`}>
      <input type="radio" name={name} className="sr-only" checked={checked} onChange={onPick} aria-label={choice?.title} />
      <GlyphTile size={30}>
        <Icon className="h-4 w-4" aria-hidden="true" />
      </GlyphTile>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <b className="text-[13.5px] font-[650] text-[var(--ink)]">{choice?.title}</b>
        <span className="text-xs text-[var(--ink-2)]">{choice?.line}</span>
      </span>
    </label>
  );
}

function DiskCard({ disk, checked, name, onPick }: { disk: MapDisk; checked: boolean; name: string; onPick: () => void }) {
  const type = useDiskKind(disk.serial);
  const line = [disk.role === 'backup' ? 'Backup disk' : usesText(disk), type, disk.attached ? '' : 'Not connected'].filter(Boolean).join(' · ');
  return (
    <label className={`${CARD} cursor-pointer ${cardTone(checked)}`}>
      <input type="radio" name={name} className="sr-only" checked={checked} onChange={onPick} aria-label={disk.name} />
      <MapDiskJar disk={disk} size={30} />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <b className="truncate text-sm font-semibold text-[var(--ink)]">{disk.name}</b>
        <span className="text-[12.5px] text-[var(--ink-2)]">{line}</span>
      </span>
      <DiskSpacePill disk={disk} />
    </label>
  );
}

function BareDiskCard({ disk, checked, name, onPick }: { disk: BackupDisk; checked: boolean; name: string; onPick: () => void }) {
  const label = friendlyDiskName({ name: disk.label, model: disk.model, serial: disk.serial, size: disk.sizeBytes });
  return (
    <label className={`${CARD} cursor-pointer ${cardTone(checked)}`}>
      <input type="radio" name={name} className="sr-only" checked={checked} onChange={onPick} aria-label={label} />
      <GlyphTile size={30}>
        <HardDrive className="h-4 w-4" aria-hidden="true" />
      </GlyphTile>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <b className="truncate text-sm font-semibold text-[var(--ink)]">{label}</b>
        <span className="text-[12.5px] text-[var(--ink-2)]">Backup disk{disk.mount ? '' : ' · Not connected'}</span>
      </span>
    </label>
  );
}

export function DestinationWhereStep({ kind, editing, diskSerial, backupDisks, onKind, onDisk }: Props) {
  const kindName = useId();
  const diskName = useId();
  const { map } = useStorageMap();
  // Exactly the disks the server offers for a USB destination (backup-role disks); internal disks belong to "Disk in this server". The map only gives a listed disk its jar and space.
  const mapBySerial = new Map((map?.disks ?? []).map((d) => [d.serial, d]));
  const offered = backupDisks.map((b) => ({ b, disk: mapBySerial.get(b.serial) }));
  return (
    <div className="flex flex-col gap-3">
      {editing ? (
        <KindCard kind={kind} checked name={kindName} onPick={() => undefined} />
      ) : (
        <div role="radiogroup" aria-label="Kind of destination" className="flex flex-col gap-2">
          {KIND_CHOICES.map((c) => (
            <KindCard key={c.kind} kind={c.kind} name={kindName} checked={kind === c.kind} onPick={() => onKind(c.kind)} />
          ))}
        </div>
      )}
      {editing ? <p className="text-[12.5px] text-[var(--ink-2)]">The kind of a destination cannot change.</p> : null}
      {kind === 'usb' ? (
        <div role="radiogroup" aria-label="Backup disk" className="flex flex-col gap-2 pt-1">
          <p className="text-[12.5px] font-medium text-[var(--ink-2)]" aria-hidden="true">
            Which disk
          </p>
          {offered.map(({ b, disk }) =>
            disk ? (
              <DiskCard key={b.serial} disk={disk} name={diskName} checked={b.serial === diskSerial} onPick={() => onDisk(b.serial, disk.name)} />
            ) : (
              <BareDiskCard key={b.serial} disk={b} name={diskName} checked={b.serial === diskSerial} onPick={() => onDisk(b.serial, friendlyDiskName({ name: b.label, model: b.model, serial: b.serial, size: b.sizeBytes }))} />
            ),
          )}
          {offered.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">Yard knows no backup disk yet. Give one the Backup role under Storage.</p> : (
            <p className="text-[12.5px] text-[var(--ink-2)]">Backups are written to a folder on this disk whenever it is connected.</p>
          )}
        </div>
      ) : null}
    </div>
  );
}
