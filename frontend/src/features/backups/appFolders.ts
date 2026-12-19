/**
 * @file appFolders.ts
 * @description Which Yard folders come with an app in a backup, from the coverage list: the app's own files folders (in its backup unless the backup leaves them out) and the other folders it uses (backed up only when added as folders). Also the set of folders that belong to an app, which the picker does not offer on their own, and the folders a draft's apps bring along, for the total size. Pure, so it is tested without a screen.
 * Used by: JobPicker, JobWhatStep, JobEditor.
 */
import type { Coverage, FolderRef } from '@/api';

export interface AppFolderSet {
  files: FolderRef[];
  uses: FolderRef[];
}

const NONE: AppFolderSet = { files: [], uses: [] };

export function appFoldersOf(coverage: Coverage | null, slug: string): AppFolderSet {
  const item = coverage?.items.find((i) => i.kind === 'app' && i.ref === slug);
  return item ? { files: item.files ?? [], uses: item.uses ?? [] } : NONE;
}

/** Folders that are some app's own files: offered with the app, not as folders of their own. */
export function ownedFolderPaths(coverage: Coverage | null): Set<string> {
  return new Set((coverage?.items ?? []).filter((i) => i.kind === 'folder' && i.owner).map((i) => i.ref));
}

/** The own files folders the chosen apps bring into the backup (left-out ones excluded). */
export function filesBroughtBy(coverage: Coverage | null, apps: readonly string[], skipFiles: readonly string[]): string[] {
  return apps.filter((slug) => !skipFiles.includes(slug)).flatMap((slug) => appFoldersOf(coverage, slug).files.map((f) => f.path));
}
