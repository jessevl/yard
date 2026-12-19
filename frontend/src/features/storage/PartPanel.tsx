/**
 * @file PartPanel.tsx
 * @description A part of a disk in the side panel: one sentence on what it is and which apps use it, its size, last backup and where it is, and "If <disk> failed" with the disk's sentence from the storage map.
 * Used by: the Disks screen, through the shell's side panel slot.
 */
import { useState } from 'react';
import type { MapDisk, MapPart } from '@/api';
import { Clock, Folder, HardDrive } from '@/icons/chrome';
import { isSuiteApp } from '@/lib/moveRequests';
import { backupChip, lastBackupText, partSentence, sizeText } from '@/lib/storageMapText';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { StatusChip } from '@/ui/StatusChip';
import { MovePartDialog } from './MovePartDialog';

export function PartPanel({ part, disk }: { part: MapPart; disk: MapDisk }) {
  const chip = backupChip(part.backup.state);
  const [moving, setMoving] = useState(false);
  // A suite app's data folder holds its database: its files move with Move files and its app data with Move app data, never as a bind.
  const movable = (part.kind === 'folder' || part.kind === 'share' || (part.kind === 'app' && !isSuiteApp(part.ref))) && disk.mounted && !!part.path;
  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="part-panel">
      <p className="text-[13.5px] leading-normal text-[var(--ink)]">{partSentence(part, disk)}</p>
      <div className="flex flex-col gap-1.5">
        <Property icon={HardDrive} label="Size">
          <span className="tabular-nums" title={sizeText(part.bytes, part.state, part.error).title}>
            {sizeText(part.bytes, part.state, part.error).text}
          </span>
        </Property>
        {chip ? (
          <Property icon={Clock} label="Last backup">
            <StatusChip status={chip} />
            <span className="text-[12.5px] text-[var(--ink-2)]">{lastBackupText(part)}</span>
          </Property>
        ) : null}
        {part.path ? (
          <Property icon={Folder} label="Where">
            <span className="truncate font-mono text-[12px]" title={part.path}>
              {part.path}
            </span>
          </Property>
        ) : null}
      </div>
      {movable ? (
        <div className="flex flex-wrap gap-2">
          <button type="button" className={OUTLINE_BUTTON} onClick={() => setMoving(true)}>
            Move
          </button>
        </div>
      ) : null}
      {moving ? <MovePartDialog part={part} disk={disk} onClose={() => setMoving(false)} /> : null}
      <PanelSection title={`If ${disk.name} failed`}>
        <PanelNote>{disk.ifLost}</PanelNote>
      </PanelSection>
    </div>
  );
}
