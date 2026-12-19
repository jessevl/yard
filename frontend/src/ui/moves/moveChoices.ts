/**
 * @file moveChoices.ts
 * @description The disks the move dialog's "To" step lists, each with the plain reason it cannot be chosen when it cannot: the disk the data is on now ("They are here now"), the backup disk ("Only for Yard's backups"), one that is not set up for that use, or one that is not connected. Also the request that takes a finished move's data back. Pure, so every reason is tested. The server checks the move again; this only offers sensible choices.
 * Used by: MovePlanDialog.
 */
import type { MapDisk, Move, MoveKind, MoveRequest, StorageMap } from '@/api';
import { appFilesRequest, appStateRequest } from '@/lib/moveRequests';

export interface DiskChoice {
  disk: MapDisk;
  /** Why the disk cannot be chosen; null when it can. */
  reason: string | null;
}

/** The use a move needs on its disk: app data goes to an Apps disk, everything else to a Files disk. */
function needed(kind: MoveKind): 'apps' | 'files' {
  return kind === 'app-state' ? 'apps' : 'files';
}

/** The disks of the map a move of this kind could land on or be told apart from: Yard's own disks, the ones that can be used first. */
export function choicesFor(kind: MoveKind, map: StorageMap | null, sourceSerial: string | null): DiskChoice[] {
  const use = needed(kind);
  const choices = (map?.disks ?? [])
    .filter((d) => d.role === 'system' || d.role === 'data' || d.role === 'backup')
    .map<DiskChoice>((disk) => {
      let reason: string | null = null;
      if (disk.role === 'backup') reason = "Only for Yard's backups";
      else if (disk.serial === sourceSerial) reason = use === 'apps' ? 'It is here now' : 'They are here now';
      else if (!disk.attached) reason = 'Not connected';
      else if (!disk.mounted) reason = 'Not ready';
      else if (!disk.use.includes(use)) reason = use === 'apps' ? 'Not set up for app data' : 'Not set up for files';
      return { disk, reason };
    });
  return [...choices.filter((c) => !c.reason), ...choices.filter((c) => c.reason)];
}

/** "For files" or "For app data and files": what a disk is set up for, in the words of the move. */
export function usesText(disk: Pick<MapDisk, 'use'>): string {
  // Read from the uses, not from purposeWords' wording, so renaming the words cannot turn every disk into "Not set up".
  const apps = disk.use.includes('apps');
  const files = disk.use.includes('files');
  return apps && files ? 'For app data and files' : apps ? 'For app data' : files ? 'For files' : 'Not set up';
}

/** The first letter capitalised: "about 6 minutes" as a fact's value. */
export function sentence(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** The request that takes a finished move's data back to the disk it came from. */
export function moveBackRequest(move: Move): MoveRequest {
  return move.kind === 'app-state' ? appStateRequest(move.app, move.sourceDisk) : appFilesRequest(move.app, move.sourceDisk);
}
