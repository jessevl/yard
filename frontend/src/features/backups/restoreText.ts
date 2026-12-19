/**
 * @file restoreText.ts
 * @description The words of the restore panel that depend on what the chosen restore point can actually do: an app whose files are listed by name can restore the whole app ("Everything") or some files, and some files can be copied to a folder on the box under their own names, downloaded and, when the app takes them (it is running and new enough), put straight back into the app. Pure, so the sentences are tested.
 * Used by: RestorePanel, NamesActions.
 */

export interface RestoreCan {
  /** The app's name when the restore point holds an app, else null. */
  appName: string | null;
  /** The files can be chosen by name (the app lists them). */
  byName: boolean;
  /** "Some files" is the choice now (always for a folder). */
  some: boolean;
  /** Chosen files can go straight back into the app now. */
  into?: boolean;
}

/** The panel's opening text, one paragraph per line: says up front what each choice does. */
export function introText({ appName, byName, into }: RestoreCan): string {
  if (appName && byName && into) {
    return `Pick a day. Choose Everything to put ${appName} back as it was.\nOr choose Some files: they can go straight back into ${appName}, be copied to a folder on this box under their own names, or be downloaded.\nNothing changes until you confirm.`;
  }
  if (appName && byName) {
    return `Pick a day. Choose Everything to put ${appName} back as it was.\nOr choose Some files: they are copied to a folder on this box under their own names. They are not put back into ${appName}.\nNothing changes until you confirm.`;
  }
  return 'Pick a day, browse what was saved, tick a file or folder, then put it back in its place, in another folder, or download it. Nothing changes until you confirm.';
}

/** The title of the last step. */
export function lastStepTitle({ appName, byName, some, into }: RestoreCan): string {
  if (appName && !some) return 'Put it back';
  if (appName && byName && into) return 'Put back, copy or download';
  if (appName && byName) return 'Copy to a folder or download';
  return 'Put it back or download it';
}

/** The line under "Some files". */
export function someLine({ appName, byName, into }: RestoreCan, chosen: number): string {
  if (appName && byName && into) return chosen > 0 ? `${chosen} chosen · put back into ${appName}, copied to a folder or downloaded` : `Put back into ${appName}, copied to a folder or downloaded`;
  if (appName && byName) return chosen > 0 ? `${chosen} chosen · copied to a folder, not put back into ${appName}` : `Copied to a folder on this box, not put back into ${appName}`;
  return chosen > 0 ? `${chosen} chosen` : 'Tick the files or folders below';
}

/** The line under the "copy to a folder" card of a restore by name. */
export function copyLine(appName: string, into = false): string {
  return into ? 'Copied under their own names, to look at or to use elsewhere.' : `Copied under their own names. They are not put back into ${appName}; to do that, restore Everything.`;
}

export const intoTitle = (app: string) => `Back into ${app}`;

/** The line under the "Back into <app>" card. */
export const intoLine = (app: string) => `The chosen files go back into their folders in ${app}. Nothing there is replaced.`;

/** What will happen, shown when the card is open. */
export const intoWhat = (app: string) =>
  `A file that is still there unchanged is skipped. If another file has the same name now, the restored one gets “(2)”. Pages, task lists and whiteboards are not included: they come back when you restore all of ${app}.`;

export const intoButton = (n: number) => `Put back ${n} ${n === 1 ? 'item' : 'items'}`;

/** How many files the job says it put back ("Put back 4 files into Drift."), or null when it said nothing of the kind. */
export function putBackCount(lines: readonly string[]): number | null {
  for (const line of lines) {
    const m = /(?:^|\s)Put back (\d+) files? into /.exec(line);
    if (m) return Number(m[1]);
  }
  return null;
}

/** The finished line of a put back. */
export function intoDone(app: string, lines: readonly string[]): string {
  const n = putBackCount(lines);
  if (n === null) return 'Done.';
  if (n === 0) return `Done. Nothing new needed to go back into ${app}.`;
  return `Done. ${n} ${n === 1 ? 'file is' : 'files are'} back in ${app}.`;
}
