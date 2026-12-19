/**
 * @file HardwareDisks.tsx
 * @description The Disks and Sensors cards of Hardware. Disks are rows: the jar from the storage map, the model, "path · serial" in mono, the type as a tag, the size, a status word (health, with the temperature when the disk reports one), its name in Storage and a chevron to the disk. Sensors lists every temperature with its tick gauge and the fans, or says no fans were found.
 * Used by: HardwarePage.
 */
import type { Disk, HostHardware, MapDisk, StorageMap } from '@/api';
import { ChevronRight, Thermometer } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { NewJar, DiskJar, FilesystemJar, type JarLayer } from '@/pictures/jars';
import { diskHealthStatus } from '@/ui/status';
import { segmentsOfDisk } from '@/ui/space/kinds';
import { AppLink } from '@frameer/shell/AppLink';
import { FactTag } from '@frameer/components/ui/FactTag';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { TickGauge } from '@frameer/components/ui/TickGauge';
import { CardHead } from './HardwareCards';

type HardwareDisk = HostHardware['disks'][number];

function layersOf(disk: MapDisk | undefined): JarLayer[] | undefined {
  return disk && disk.bytes > 0 ? segmentsOfDisk(disk).map((s) => ({ kind: s.kind, percent: (s.bytes / disk.bytes) * 100 })) : undefined;
}

function Jar({ disk, mapDisk }: { disk: Disk | undefined; mapDisk: MapDisk | undefined }) {
  if (disk && disk.usage) return <DiskJar disk={disk} size={34} layers={layersOf(mapDisk)} />;
  if (mapDisk && mapDisk.bytes > 0) return <FilesystemJar used={Math.max(0, mapDisk.bytes - mapDisk.free)} total={mapDisk.bytes} layers={layersOf(mapDisk)} />;
  return <NewJar size={34} />;
}

function DiskRow({ hw, disk, mapDisk }: { hw: HardwareDisk; disk: Disk | undefined; mapDisk: MapDisk | undefined }) {
  const notSetUp = !disk || disk.new || (!disk.managed && !mapDisk);
  const health = disk ? diskHealthStatus(disk.health) : null;
  const finding = disk?.findings[0]?.title;
  const temp = disk?.temperature != null ? ` · ${Math.round(disk.temperature)} °C` : '';
  const target = disk ? `/storage?open=${encodeURIComponent(disk.serial)}` : '/storage';
  return (
    <li className="grid min-w-0 items-center gap-x-4 gap-y-1 border-t border-[var(--line)] px-4 py-3 first:border-t-0 [grid-template-columns:44px_minmax(0,1.4fr)_auto_72px_minmax(0,1.1fr)_minmax(0,0.8fr)_20px]">
      <Jar disk={disk} mapDisk={mapDisk} />
      <span className="min-w-0">
        <span className="block truncate text-[13.5px] font-[650] text-[var(--ink)]">{hw.model || hw.name}</span>
        <span className="block truncate font-mono text-xs text-[var(--ink-2)]">
          {hw.path}
          {hw.serial ? ` · ${hw.serial}` : ''}
        </span>
      </span>
      <FactTag>{hw.kind}</FactTag>
      <span className="text-right text-[13px] font-[650] tabular-nums text-[var(--ink)]">{formatBytes(hw.size)}</span>
      <span className="min-w-0">
        {notSetUp ? (
          <StatusWord tone="quiet">Not set up</StatusWord>
        ) : health && health.tone !== 'ok' && finding ? (
          <StatusWord tone={health.tone === 'bad' ? 'bad' : 'warn'}>{finding}</StatusWord>
        ) : health ? (
          <StatusWord tone={health.tone === 'ok' ? 'ok' : health.tone === 'warn' ? 'warn' : health.tone === 'bad' ? 'bad' : 'quiet'}>{`${health.label}${temp}`}</StatusWord>
        ) : null}
      </span>
      <span className="min-w-0 truncate text-[13px] text-[var(--ink-2)]">
        {notSetUp ? (
          <AppLink href={target} className="font-medium text-[var(--coral-ink)] hover:underline">
            Set up
          </AppLink>
        ) : (
          (mapDisk?.name ?? disk?.name ?? '')
        )}
      </span>
      <AppLink href={target} aria-label={`Open ${hw.model || hw.name} in Storage`} className="text-[var(--ink-3)] hover:text-[var(--ink)]">
        <ChevronRight className="h-4 w-4" aria-hidden="true" />
      </AppLink>
    </li>
  );
}

export function DisksSection({ hardware, disks, map }: { hardware: HostHardware; disks: readonly Disk[]; map: StorageMap | null }) {
  const rows = hardware.disks.map((hw) => {
    const disk = disks.find((d) => (hw.serial && d.serial === hw.serial) || d.path === hw.path);
    return { hw, disk, mapDisk: disk ? map?.disks.find((m) => m.serial === disk.serial) : undefined };
  });
  const inUse = rows.filter((r) => r.disk && !r.disk.new && (r.disk.managed || r.mapDisk)).length;
  return (
    <section aria-label="Disks" className="flex flex-col gap-2.5">
      <div className="flex items-baseline gap-2.5">
        <h2 className="text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">Disks</h2>
        <span className="text-[12.5px] text-[var(--ink-2)]">
          {rows.length} found · {inUse} in use
        </span>
        <span className="flex-1" />
        <AppLink href="/storage" className="text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline">
          Storage
        </AppLink>
      </div>
      <ul className="m-0 flex list-none flex-col overflow-x-auto rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-0">
        {rows.map((r) => (
          <DiskRow key={r.hw.path} {...r} />
        ))}
      </ul>
    </section>
  );
}

export function SensorsCard({ sensors }: { sensors: HostHardware['sensors'] }) {
  const none = sensors.temps.length === 0 && sensors.fans.length === 0;
  const readings = [
    ...sensors.temps.map((t) => ({
      key: `${t.chip}:${t.label}`,
      label: t.label || t.chip,
      node: (
        <span className="inline-flex items-center gap-2.5 whitespace-nowrap">
          {`${Math.round(t.value)} °C`}
          <TickGauge value={t.value} />
        </span>
      ),
    })),
    ...sensors.fans.map((f) => ({ key: `fan:${f.chip}:${f.label}`, label: f.label || f.chip, node: <span>{`${Math.round(f.value)} rpm`}</span> })),
  ];
  return (
    <section aria-label="Sensors" className="flex min-w-0 flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
      <CardHead
        icon={<Thermometer className="h-5 w-5" />}
        title="Sensors"
        sub={none ? 'This server reports no temperatures or fans.' : `What the board reports${sensors.fans.length === 0 ? ' · no fans found' : ''}`}
      />
      {readings.length > 0 ? (
        <div className="grid gap-3 md:grid-cols-2">
          {[readings.slice(0, Math.ceil(readings.length / 2)), readings.slice(Math.ceil(readings.length / 2))]
            .filter((half) => half.length > 0)
            .map((half, i) => (
              <Facts key={i}>
                {half.map((r) => (
                  <Fact key={r.key} label={r.label}>
                    {r.node}
                  </Fact>
                ))}
              </Facts>
            ))}
        </div>
      ) : null}
    </section>
  );
}
