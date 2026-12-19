/**
 * @file prebuiltText.ts
 * @description The words of the Pre-built apps rows: the placement line ("Databases on system · files on data1"), the state of a row as a status chip, which disks can take an app's files, and the offer to move the files of an app whose files are still inside `./data` ("Files are on the system disk. Move them to data (8 TB)?"). Pure, so the page, the first-run step and the app's Data section say the same thing.
 * Used by: the Pre-built apps page, the first-run apps step, PrebuiltRow and the app's Data section.
 */
import type { Disk, Move, Placement, PrebuiltState } from '@/api';
import { appStatus, type Status } from '@/ui/status';
import { friendlyDiskName } from './diskName';
import { formatBytes } from './format';
import { isOpen } from './moveText';

/** A disk in words: "8 TB Seagate" from its size and model, its name when Yard does not know them. */
function diskWords(ref: { serial: string; name: string }, disks: readonly Disk[] | undefined): string {
  const d = disks?.find((x) => x.serial === ref.serial);
  // The model and size are what the disks step called it; the name Yard gave it later (data1) is for Storage.
  return d ? friendlyDiskName({ ...d, name: d.model ? undefined : d.name }) : ref.name;
}

/** One line on where an app's state and files live; empty until the placement is known. */
export function placementLine(p: Placement | undefined | null, opts: { wizard?: boolean; disks?: readonly Disk[] } = {}): string {
  if (!p || !p.state) return '';
  if (p.files) return opts.wizard ? `App data on the system disk · Files on the ${diskWords(p.files, opts.disks)} disk` : `App data on the ${p.state.name} disk · Files on the ${p.files.name} disk`;
  return opts.wizard ? `All on the ${p.state.name} disk. Add a disk for files later and Yard can move them.` : `All on the ${p.state.name} disk`;
}

/** The status chip of a state, or null for "not installed", which is plain text. */
export function prebuiltStatus(state: PrebuiltState, waitingFor?: readonly string[]): Status | null {
  switch (state) {
    case 'not-installed':
      return null;
    case 'installing':
      return { tone: 'info', icon: 'spin', label: 'Installing' };
    case 'attention':
      return { tone: 'warn', icon: 'alert', label: 'Needs attention' };
    case 'running':
    case 'waiting':
    case 'stopped':
      return appStatus(state, waitingFor);
  }
}

/** The disks an install can put an app's files on: attached, mounted, kept for files, and a data disk (the system disk already holds ./data). */
export function filesDisks(disks: readonly Disk[]): Disk[] {
  return disks.filter((d) => d.role === 'data' && d.attached && d.mounted && !d.ejected && d.use.includes('files'));
}

export interface SplitOffer {
  /** Where the files are now: "the system disk", or the Apps disk's name. */
  from: string;
  to: Disk;
  /** "Files are on the system disk. Move them to data (8 TB)?" */
  sentence: string;
}

/**
 * The offer to move an installed app's files off the disk that holds its ./data.
 * Only while a Files disk other than that one is ready and no move of the app is open. The disk named is the one holding
 * ./data, which is the system disk unless /srv/yard/apps is bound from an Apps disk.
 */
export function splitOffer(slug: string, placement: Placement | undefined | null, disks: readonly Disk[], moves: readonly Move[] | null): SplitOffer | null {
  if (!placement?.filesInState || !placement.state) return null;
  if (moves === null || moves.some((m) => m.app === slug && isOpen(m))) return null;
  const state = placement.state;
  const to = filesDisks(disks).find((d) => d.serial !== state.serial);
  if (!to) return null;
  const here = disks.find((d) => d.serial === state.serial);
  const from = here?.role === 'system' || (!here && state.name === 'system') ? 'the system disk' : state.name;
  return { from, to, sentence: `Files are on ${from}. Move them to ${to.name} (${formatBytes(to.size)})?` };
}
