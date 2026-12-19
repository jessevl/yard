/**
 * @file OverviewCards.tsx
 * @description The cards under the tiles: Apps (the apps that most need a look, then the busiest, with state, CPU and memory), Disks (each data filesystem’s use from the storage summary, with its SMART verdict), Activity (the newest entries). On a phone, the app list as a single column. Each Disks row starts with a small jar, and the card ends with the storage map’s sentence on what is backed up.
 * Used by: OverviewPage.
 */
import { useEffect, type ReactNode } from 'react';
import type { ActivityEntry, App, Disk, MapDisk, StorageMap, StorageSummary } from '@/api';
import { formatBytes, formatPercent, formatWhen } from '@/lib/format';
import { linkHref } from '@/lib/links';
import { useStorageMap } from '@/lib/useStorageMap';
import { AlertTriangle, Check } from '@/icons/chrome';
import { AppLink } from '@frameer/shell/AppLink';
import { Card, CardHeader } from '@/ui/Card';
import { AppIcon, CORAL_BUTTON } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { Meter } from '@/ui/Meter';
import { useDisksStore } from '@/stores/disksStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { activityStatus, appStatus, diskHealthStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { dataSummary } from './dataSummary';
import { topApps } from './topApps';
import { EmptyScene } from '@/pictures/empty';
import { DiskJar, FilesystemJar, type JarLayer } from '@/pictures/jars';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { SpaceBar } from '@/ui/space/SpaceBar';
import { segmentsOfDisk } from '@/ui/space/kinds';
import { useServerTotals } from '@/lib/serverTotals';
import { wordTone } from './statusTone';
import { usePictureStore } from '@/stores/pictureStore';

/** A row that lifts its container in the yard while the pointer or focus is on it. It adds no box of its own, so the table keeps its grid. */
function LiftsContainer({ slug, children }: { slug: string; children: ReactNode }) {
  const set = usePictureStore.getState().setHoveredApp;
  // A row that goes away while the pointer is on it must not leave its container lifted.
  useEffect(
    () => () => {
      if (usePictureStore.getState().hoveredApp === slug) usePictureStore.getState().setHoveredApp(null);
    },
    [slug],
  );
  return (
    <div role="none" className="contents" onPointerEnter={() => set(slug)} onPointerLeave={() => set(null)} onFocus={() => set(slug)} onBlur={() => set(null)}>
      {children}
    </div>
  );
}

function AppStateWord({ app }: { app: App }) {
  const status = appStatus(app.state, app.waitingFor);
  return <StatusWord tone={wordTone(status)}>{status.label}</StatusWord>;
}

function containersLine(app: App): string {
  const n = app.containers.length;
  const where = app.webPort ? `:${app.webPort} · ` : '';
  return `${where}${n} ${n === 1 ? 'container' : 'containers'}`;
}

export function AppsCard({ apps, total, containers }: { apps: readonly App[]; total: number; containers: number }) {
  const shown = topApps(apps, 5);
  const updates = apps.filter((app) => app.managed && app.updateAvailable).length;
  return (
    <Card label="Apps">
      <CardHeader
        title="Apps"
        meta={`${total} ${total === 1 ? 'app' : 'apps'} · ${containers} containers${updates > 0 ? ` · ${updates} ${updates === 1 ? 'update' : 'updates'} available` : ''}`}
        link={{ href: '/apps', label: 'All apps' }}
      />
      {shown.length === 0 ? (
        <EmptyScene scene="apps">
          <EmptyState
            kind="search"
            size="compact"
            title="No apps yet"
            action={
              <AppLink href="/apps/new" className={CORAL_BUTTON}>
                New app
              </AppLink>
            }
          >
            Docker runs no apps Yard manages. Deploy one from a compose file or a single container.
          </EmptyState>
        </EmptyScene>
      ) : (
        <Table label="Apps" columns="minmax(0,1fr) 120px 64px 76px" headers={['App', 'Status', 'CPU', 'Memory']} align={[undefined, undefined, 'right', 'right']} minWidth={480}>
          {shown.map((app) => (
            <LiftsContainer key={app.slug} slug={app.slug}>
              <Row testId={`app-row-${app.slug}`}>
                <NameCell
                  icon={<AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" muted={app.state === 'stopped'} app={app} />}
                  title={
                    <AppLink href={`/apps/${app.slug}`} className="rounded-sm text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                      {app.name}
                    </AppLink>
                  }
                  meta={containersLine(app)}
                />
                <Cell>
                  <AppStateWord app={app} />
                </Cell>
                <Cell align="right" className="tabular-nums">{app.usage ? formatPercent(app.usage.cpuPercent) : '—'}</Cell>
                <Cell align="right" className="tabular-nums">{app.usage ? formatBytes(app.usage.memBytes) : '—'}</Cell>
              </Row>
            </LiftsContainer>
          ))}
        </Table>
      )}
    </Card>
  );
}

/** The phone's app list: icon, name and state, a row each. */
export function AppList({ apps }: { apps: readonly App[] }) {
  const shown = topApps(apps, 6);
  if (shown.length === 0) return null;
  return (
    <section aria-label="Apps" className="flex flex-col rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-1.5">
      {shown.map((app, index) => (
        <LiftsContainer key={app.slug} slug={app.slug}>
          <AppLink
            href={`/apps/${app.slug}`}
            className={`flex min-h-12 items-center gap-3 py-2 text-[13.5px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${index ? 'border-t border-[var(--line)]' : ''}`}
          >
            <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" muted={app.state === 'stopped'} app={app} />
            <span className="min-w-0 flex-1 truncate font-[550]">{app.name}</span>
            <StatusChip status={appStatus(app.state, app.waitingFor)} />
          </AppLink>
        </LiftsContainer>
      ))}
    </section>
  );
}

/** A disk's jar layers: its kinds as shares of the whole disk. */
function layersOf(disk: MapDisk | undefined): JarLayer[] | undefined {
  if (!disk || disk.bytes <= 0) return undefined;
  return segmentsOfDisk(disk).map((s) => ({
    kind: s.kind,
    percent: (s.bytes / disk.bytes) * 100,
  }));
}

/** What a bay shows: a name, the room left and the disk and map disk behind it, when there are any. */
interface BayInfo {
  key: string;
  name: string;
  size: number;
  used: number;
  disk: Disk | undefined;
  mapDisk: MapDisk | undefined;
  /** False for a disk that is mounted but whose room has not been read yet (just set up): no "0 B free". */
  measured: boolean;
}

/** The bays: every attached disk of the storage map, else the data filesystems of the storage summary. */
function baysOf(map: StorageMap | null, disks: readonly Disk[] | undefined, filesystems: StorageSummary['filesystems']): BayInfo[] {
  const mapped = map?.disks.filter((d) => d.attached && d.bytes > 0) ?? [];
  if (mapped.length > 0) {
    return mapped.map((m) => {
      const disk = disks?.find((d) => d.serial === m.serial);
      return { key: m.serial, name: m.name, size: m.bytes, used: Math.max(0, m.bytes - m.free), disk, mapDisk: m, measured: !(m.free === 0 && disk?.usage === null) };
    });
  }
  return filesystems.map((fs) => {
    const disk = disks?.find((d) => d.path === `/dev/${fs.disk}`);
    return {
      key: fs.mount,
      name: fs.label || (fs.mount === '/' ? 'system' : fs.mount.split('/').pop() || fs.device),
      size: fs.size,
      used: fs.used,
      disk,
      mapDisk: undefined,
      measured: true,
    };
  });
}

/** The shelf of bays: a jar, the name and how much is free, or a word when the disk needs a look. */
function Bay({ bay }: { bay: BayInfo }) {
  const { disk, mapDisk } = bay;
  const health = disk && disk.health !== 'unknown' ? diskHealthStatus(disk.health) : null;
  const needsLook = health && health.tone !== 'ok';
  const layers = layersOf(mapDisk);
  const body = (
    <>
      {disk ? <DiskJar disk={disk} size="small" layers={layers} /> : <FilesystemJar used={bay.used} total={bay.size} layers={layers} />}
      <span className="max-w-full truncate text-[13px] font-[650] text-[var(--ink)]">{bay.name}</span>
      {health && needsLook ? (
        <StatusWord tone={wordTone(health)}>{health.label}</StatusWord>
      ) : (
        <span className="text-xs text-[var(--ink-2)]">{bay.measured ? `${formatBytes(Math.max(0, bay.size - bay.used))} free` : 'Reading the room…'}</span>
      )}
    </>
  );
  const cls = 'flex min-w-0 flex-col items-center gap-1.5 rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-2 py-3 text-center';
  return (
    <li className="min-w-0">
      {disk ? (
        <AppLink
          href={`/storage?open=${encodeURIComponent(disk.serial)}`}
          className={`${cls} hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]`}
        >
          {body}
        </AppLink>
      ) : (
        <div className={cls}>{body}</div>
      )}
    </li>
  );
}

export function DisksCard({ storage }: { storage: StorageSummary | null }) {
  const filesystems = storage?.filesystems ?? [];
  const disks = useDisksStore((s) => s.list?.disks);
  useEffect(() => {
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, []);
  const { map } = useStorageMap();
  const coverage = useBackupsStore((s) => s.coverage);
  useEffect(() => {
    if (!useBackupsStore.getState().coverage) void useBackupsStore.getState().loadCoverage();
  }, []);
  const watched = disks?.filter((d) => d.health === 'watch' || d.health === 'failed').length ?? 0;
  const meta = !disks ? undefined : watched > 0 ? `${watched} ${watched === 1 ? 'disk needs' : 'disks need'} a look` : 'All disks healthy';
  const counted = useServerTotals();
  const space = counted && counted.disks > 0 ? { segments: counted.segments, total: counted.total, free: Math.max(0, counted.total - counted.used) } : null;
  const bays = baysOf(map, disks, filesystems);
  const total = space ? { size: space.total, used: space.total - space.free, free: space.free } : storage?.total;
  return (
    <Card label="Disks">
      <CardHeader title="Disks" meta={meta} link={{ href: '/storage', label: 'Storage' }} />
      {bays.length === 0 ? (
        <EmptyState kind="search" size="compact">
          {storage ? 'Yard found no data filesystems.' : 'Reading the disks…'}
        </EmptyState>
      ) : (
        <>
          <ul
            className="grid gap-2.5"
            style={{
              gridTemplateColumns: 'repeat(auto-fill, minmax(96px, 1fr))',
            }}
          >
            {bays.map((bay) => (
              <Bay key={bay.key} bay={bay} />
            ))}
          </ul>
          {space ? (
            <SpaceBar segments={space.segments} total={space.total} label="Space used on all disks" />
          ) : total ? (
            <Meter percent={total.size > 0 ? (total.used / total.size) * 100 : 0} label="Storage used" />
          ) : null}
          {total ? (
            <p className="flex justify-between gap-3 text-[12.5px] tabular-nums text-[var(--ink-2)]">
              <span>
                <b className="font-[650] text-[var(--ink)]">{formatBytes(total.used)} used</b> of {formatBytes(total.size)}
              </span>
              <span>{formatBytes(total.free)} free</span>
            </p>
          ) : null}
        </>
      )}
      {map?.summary.sentence ? <DataSentence summary={dataSummary(map.summary, coverage?.items)} /> : null}
    </Card>
  );
}

/** The storage map's one sentence on whether what matters is backed up, with an icon and, when it is not all well, the way to Backups. */
function DataSentence({ summary }: { summary: { sentence: string; worst: string } }) {
  const well = summary.worst === 'covered';
  return (
    <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1.5 border-t border-[var(--line)] pt-3 text-[13px] text-[var(--ink)]" data-testid="data-sentence">
      {well ? (
        <Check className="h-4 w-4 flex-shrink-0 text-[var(--hue-green-ink)]" aria-hidden="true" />
      ) : (
        <AlertTriangle className="h-4 w-4 flex-shrink-0 text-[var(--hue-orange-ink)]" aria-hidden="true" />
      )}
      <span className="min-w-0 flex-1">{summary.sentence}</span>
      {well ? null : (
        <AppLink
          href="/backups"
          className="flex-shrink-0 rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
        >
          See backups
        </AppLink>
      )}
    </div>
  );
}

export function ActivityCard({ items, loaded }: { items: readonly ActivityEntry[]; loaded: boolean }) {
  const shown = items.slice(0, 5);
  return (
    <Card label="Activity">
      <CardHeader title="Activity" link={{ href: '/activity', label: 'All activity' }} />
      {shown.length === 0 ? (
        <EmptyState kind="activity" size="compact">
          {loaded ? 'Nothing has happened since Yard started watching. Starts, stops, crashes and health changes show here.' : 'Reading the activity log…'}
        </EmptyState>
      ) : (
        <ul className="flex flex-col">
          {shown.map((entry, index) => (
            <li key={entry.id} className={`flex items-center gap-3 py-2.5 text-[13.5px] ${index ? 'border-t border-[var(--line)]' : ''}`}>
              <time dateTime={entry.created} className="w-16 flex-shrink-0 font-mono text-xs text-[var(--ink-2)]">
                {formatWhen(entry.created)}
              </time>
              {entry.level === 'info' ? null : <StatusChip status={activityStatus(entry.level)} iconOnly />}
              <span className="min-w-0 flex-1">
                {entry.link ? (
                  <AppLink href={linkHref(entry.link)} className="rounded-sm text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                    {entry.title}
                  </AppLink>
                ) : (
                  entry.title
                )}
                {entry.count > 1 ? <span className="text-[var(--ink-2)]"> · {entry.count}×</span> : null}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
