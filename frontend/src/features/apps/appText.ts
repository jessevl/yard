/**
 * @file appText.ts
 * @description How an app is named in a line: where it answers when it has no route (its web port on the name this page was opened with) and the quiet line under its name, which says what an app is doing while it deploys, updates or is removed.
 * Used by: the app screens.
 */
import type { App, Container, Disk, Mount } from '@/api';
import { friendlyDiskName } from '@/lib/diskName';

/** "4 containers · set up from a file", "1 container · host network". */
export function appMeta(app: App): string {
  if (app.state === 'deploying') return 'Deploying… the first start can take a few minutes';
  if (app.state === 'removing') return 'Removing…';
  if (app.state === 'updating') return 'Updating… pulling images and waiting for health';
  const n = app.containers.length;
  const extra = app.gpu ? 'GPU passthrough' : app.hostNetwork ? 'host network' : app.kind === 'container' ? 'started by hand' : 'set up from a file';
  return `${n} ${n === 1 ? 'container' : 'containers'} · ${extra}`;
}

/** The app's main container: the one running the app's image, else the first. */
export function mainContainer(app: App): Container | undefined {
  return app.containers.find((c) => c.image === app.image) ?? app.containers[0];
}

/** "on 8 TB Toshiba", "on 8 TB Toshiba and the system disk": the disks an app's folders sit on, from its mounts and the disks' mount points. "on this server" when none can be told. */
export function keptWhere(mounts: readonly Mount[], disks: readonly Disk[]): string {
  const names: string[] = [];
  for (const m of mounts) {
    if (m.type !== 'bind' || !m.source.startsWith('/')) continue;
    const hit = disks
      .filter((d) => d.mounted && d.mount && (d.mount === '/' || m.source === d.mount || m.source.startsWith(`${d.mount.replace(/\/$/, '')}/`)))
      .sort((a, b) => b.mount.length - a.mount.length)[0];
    if (!hit) continue;
    const name = hit.role === 'system' ? 'the system disk' : friendlyDiskName({ ...hit, name: hit.model ? undefined : hit.name });
    if (!names.includes(name)) names.push(name);
  }
  if (names.length === 0) return 'on this server';
  return `on ${names.join(' and ')}`;
}
