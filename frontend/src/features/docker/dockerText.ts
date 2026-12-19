/**
 * @file dockerText.ts
 * @description The Docker pages' pure helpers: finding the row a `?open=` value names (ids, short ids, names and tags all work, so other pages can link with whichever they have), the search and filter chips of each list, whether the apps that use a volume are backed up, and short texts.
 * Used by: the Docker pages and panels.
 */
import type { Coverage, DockerContainerRow, DockerImageRow, DockerNetworkRow, DockerVolumeRow, Port } from '@/api';

const bare = (id: string) => id.replace(/^sha256:/, '');

/** A container by full id, an id prefix of 12+ characters, or name. */
export function findContainer(rows: readonly DockerContainerRow[], ref: string | null): DockerContainerRow | undefined {
  if (!ref) return undefined;
  return rows.find((c) => c.id === ref || c.name === ref || (ref.length >= 12 && c.id.startsWith(ref)));
}

/** An image by id (with or without `sha256:`, 12+ characters when shortened) or by tag. */
export function findImage(rows: readonly DockerImageRow[], ref: string | null): DockerImageRow | undefined {
  if (!ref) return undefined;
  const id = bare(ref);
  return rows.find((i) => bare(i.id) === id || (id.length >= 12 && bare(i.id).startsWith(id)) || i.tags.includes(ref));
}

export function findVolume(rows: readonly DockerVolumeRow[], ref: string | null): DockerVolumeRow | undefined {
  return ref ? rows.find((v) => v.name === ref) : undefined;
}

/** A network by id, an id prefix of 12+ characters, or name. */
export function findNetwork(rows: readonly DockerNetworkRow[], ref: string | null): DockerNetworkRow | undefined {
  if (!ref) return undefined;
  return rows.find((n) => n.id === ref || n.name === ref || (ref.length >= 12 && n.id.startsWith(ref)));
}

export const shortId = (id: string) => bare(id).slice(0, 12);

export const imageName = (image: Pick<DockerImageRow, 'tags' | 'id'>) => image.tags[0] ?? `<untagged> ${shortId(image.id)}`;

export const volumeName = (volume: Pick<DockerVolumeRow, 'name' | 'anonymous'>) => (volume.anonymous ? `${volume.name.slice(0, 12)}… (anonymous)` : volume.name);

export type ContainerFilter = 'all' | 'running' | 'stopped';
export type ImageFilter = 'all' | 'inUse' | 'unused' | 'dangling';
export type UseFilter = 'all' | 'inUse' | 'unused';
export type Filter = ContainerFilter | ImageFilter | UseFilter;

/** Running, or about to be (restarting). */
export const isRunning = (state: string) => state === 'running' || state === 'restarting';

const has = (text: string | undefined, query: string) => (text ?? '').toLowerCase().includes(query);

/** The filter functions keep the rows that pass the chip and contain the search text in any shown field. */
export function filterContainers(rows: readonly DockerContainerRow[], filter: Filter, search: string): DockerContainerRow[] {
  const q = search.trim().toLowerCase();
  return rows.filter(
    (c) => (filter === 'all' || (filter === 'running' ? isRunning(c.state) : !isRunning(c.state))) && (!q || has(c.name, q) || has(c.image, q) || has(c.app, q) || has(c.state, q)),
  );
}

export function filterImages(rows: readonly DockerImageRow[], filter: Filter, search: string): DockerImageRow[] {
  const q = search.trim().toLowerCase();
  return rows.filter(
    (i) =>
      (filter === 'all' || (filter === 'inUse' ? i.inUse : filter === 'unused' ? !i.inUse : i.dangling)) &&
      (!q || i.tags.some((t) => has(t, q)) || has(i.id, q) || i.apps.some((a) => has(a, q))),
  );
}

export function filterVolumes(rows: readonly DockerVolumeRow[], filter: Filter, search: string): DockerVolumeRow[] {
  const q = search.trim().toLowerCase();
  return rows.filter((v) => (filter === 'all' || (filter === 'inUse' ? v.inUse : !v.inUse)) && (!q || has(v.name, q) || v.apps.some((a) => has(a, q)) || v.containers.some((c) => has(c, q))));
}

export function filterNetworks(rows: readonly DockerNetworkRow[], filter: Filter, search: string): DockerNetworkRow[] {
  const q = search.trim().toLowerCase();
  return rows.filter(
    (n) =>
      (filter === 'all' || (filter === 'inUse' ? n.inUse : !n.inUse && !n.builtin)) && (!q || has(n.name, q) || has(n.subnet, q) || n.apps.some((a) => has(a, q)) || n.containers.some((c) => has(c, q))),
  );
}

export type Backup = 'covered' | 'partly' | 'none' | 'unowned';

/**
 * Whether a backup job covers the data of the apps that use a volume. Coverage is by app (a job that backs up an app
 * includes its volumes); a volume no app uses cannot be covered by anything Yard knows of.
 */
export function volumeBackup(apps: readonly string[], coverage: Coverage | null): Backup {
  if (apps.length === 0) return 'unowned';
  const covered = apps.filter((slug) => coverage?.items.some((item) => item.kind === 'app' && item.ref === slug && item.covered));
  if (covered.length === apps.length) return 'covered';
  return covered.length > 0 ? 'partly' : 'none';
}

export const BACKUP_TEXT: Record<Backup, string> = {
  covered: 'A backup job covers the app that uses it.',
  partly: 'Only some of the apps that use it are backed up.',
  none: 'No backup job covers the app that uses it.',
  unowned: 'No app uses it, so no backup job covers it.',
};

/** Published ports as "8080→80", the rest as "internal". */
export function portsText(ports: readonly Port[]): string {
  const shown = ports.filter((p) => p.public).map((p) => `${p.public}→${p.private}${p.proto === 'udp' ? '/udp' : ''}`);
  return [...new Set(shown)].join(', ') || 'internal';
}

/** "2 containers" and so on. */
export function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}
