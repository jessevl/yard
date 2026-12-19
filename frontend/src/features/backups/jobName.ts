/**
 * @file jobName.ts
 * @description The name New backup suggests from what was picked: "Photos to Seagate Backup+ 4 TB, nightly". The person can type over it; the suggestion keeps following the choices until they do.
 * Used by: JobEditor.
 */
import type { Destination, StorageMap } from '@/api';

export interface NameParts {
  /** The names of the chosen apps. */
  apps: readonly string[];
  /** The chosen folders as paths. */
  folders: readonly string[];
  settings: boolean;
  places: readonly string[];
  kind: 'daily' | 'weekly' | 'custom';
  /** "HH:MM", for telling a nightly backup from a daily one. */
  time: string;
}

/** A folder's own name from the storage map, else the last piece of its path. */
export function folderName(map: StorageMap | null, path: string): string {
  for (const disk of map?.disks ?? []) {
    for (const part of disk.parts) if (part.kind !== 'app' && part.path === path && part.label) return part.label;
  }
  const last = path.split('/').filter(Boolean).pop() ?? path;
  return last.charAt(0).toUpperCase() + last.slice(1);
}

function joined(names: readonly string[]): string {
  if (names.length <= 2) return names.join(' and ');
  return `${names[0]}, ${names[1]} and ${names.length - 2} more`;
}

export function suggestName(parts: NameParts): string {
  const what = [...parts.apps, ...parts.folders, ...(parts.settings ? ['Yard settings'] : [])];
  if (what.length === 0 || parts.places.length === 0) return '';
  const where = parts.places.length === 1 ? (parts.places[0] ?? '') : `${parts.places.length} places`;
  const hour = Number(parts.time.slice(0, 2));
  const when = parts.kind === 'weekly' ? 'weekly' : parts.kind === 'daily' ? (hour < 6 || hour >= 22 ? 'nightly' : 'daily') : '';
  return `${joined(what)} to ${where}${when ? `, ${when}` : ''}`;
}

export function placeNamesOf(destinations: readonly Destination[], chosen: readonly string[]): string[] {
  return destinations.filter((d) => chosen.includes(d.id)).map((d) => d.name);
}
