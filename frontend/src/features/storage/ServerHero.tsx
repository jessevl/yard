/**
 * @file ServerHero.tsx
 * @description The hero card "This server" at the head of the Disks page: the size of all disks in one plain line, what is free and when the disks were last checked, the shelf of jars (one bay per disk; a dashed bay for a disk found but not set up), one bar of everything with its legend, and the strip of where new app data, files and backups go with how much of each is not backed up yet. Only what the disks and storage-map APIs say is shown.
 * Used by: the Disks page.
 */
import { placesNotBackedUp } from '@/lib/backupText';
import type { BackupsOverview, Disk, StorageMap } from '@/api';
import { formatBytes, formatDateTime } from '@/lib/format';
import { Archive, Database, Folder } from '@/icons/chrome';
import { DiskJar, NewJar } from '@/pictures/jars';
import { Kicker } from '@/ui/Card';
import { SpaceBar } from '@/ui/space/SpaceBar';
import { SpaceLegend } from '@/ui/space/SpaceLegend';
import type { ReactNode } from 'react';
import { AppLink } from '@frameer/shell/AppLink';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { agoText, backupHold, countedDisks, layersOf, serverTotals, unprotectedPlaces, wherePlaces, type Place } from './diskGroups';
import { diskStatus, diskTitle } from './diskText';
import { StatusDotWord } from '@/ui/StatusDotWord';

interface HeroProps {
  /** Every disk the page knows, new ones included. */
  disks: readonly Disk[];
  map: StorageMap | null;
  backups: BackupsOverview | null;
  /** Places in no backup, from the same coverage the Backups page counts; null until it is loaded. */
  uncovered?: number | null;
  checkedAt: string;
  selected: string | null;
  onSelect: (serial: string) => void;
  onSetup: (serial: string) => void;
}

const bayClass = (mobile: boolean) => `flex ${mobile ? 'w-full' : 'w-[104px] flex-shrink-0'} flex-col items-center gap-2.5 rounded-[18px] px-0 pb-3 pt-4 text-center focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]`;

/** The shelf: one bay per disk. A bay is a button that opens the disk (or its setup), the current one in coral. */
function Shelf({ disks, map, selected, onSelect, onSetup }: Pick<HeroProps, 'disks' | 'map' | 'selected' | 'onSelect' | 'onSetup'>) {
  const shown = disks.filter((d) => d.role !== 'ignored').slice(0, 8);
  const mobile = useIsMobile();
  const BAY = bayClass(mobile);
  return (
    <ul aria-label="Disks" className={`m-0 list-none p-0 ${mobile ? 'grid w-full grid-cols-3 gap-2' : 'flex flex-wrap items-end gap-2.5'}`} data-testid="disk-jars">
      {shown.map((disk) =>
        disk.new ? (
          <li key={disk.serial}>
            <button type="button" aria-label={`Set up the new disk ${diskTitle(disk)}`} onClick={() => onSetup(disk.serial)} className={`${BAY} border-[1.5px] border-dashed border-[var(--line-2)] bg-transparent hover:bg-[var(--hover)]`}>
              <NewJar size={62} />
              <span className="flex flex-col items-center gap-1">
                <b className="text-[13px] font-semibold text-[var(--ink-2)]">New disk</b>
                <span className="text-[11.5px] text-[var(--ink-2)]">{formatBytes(disk.size)} · not set up</span>
              </span>
            </button>
          </li>
        ) : (
          <li key={disk.serial}>
            <button
              type="button"
              aria-pressed={disk.serial === selected}
              aria-label={`${diskTitle(disk)}, ${diskStatus(disk).label}. Show details`}
              onClick={() => onSelect(disk.serial)}
              className={`${BAY} border ${disk.serial === selected ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper-2)] hover:bg-[var(--hover)]'}`}
            >
              <DiskJar disk={disk} size={62} layers={layersOf(map?.disks.find((m) => m.serial === disk.serial))} />
              <span className="flex w-full flex-col items-center gap-1 px-1">
                <b className="w-full truncate text-[13px] font-semibold text-[var(--ink)]">{diskTitle(disk)}</b>
                <StatusDotWord status={diskStatus(disk)} />
              </span>
            </button>
          </li>
        ),
      )}
    </ul>
  );
}

function Names({ names }: { names: readonly string[] }) {
  return (
    <>
      {names.map((name, i) => (
        <span key={name}>
          {i > 0 ? (i === names.length - 1 ? ' or ' : ', ') : ''}
          <b>{name}</b>
        </span>
      ))}
    </>
  );
}

function Backed({ place }: { place: Place }) {
  if (!place.any) return null;
  // No number here: the one count of places not backed up is the Backups cell's, so the pages never disagree.
  return place.unprotected === 0 ? <StatusWord tone="ok">All backed up</StatusWord> : <StatusWord tone="warn">Not all backed up</StatusWord>;
}

function WhereCell({ icon, title, children }: { icon: ReactNode; title: ReactNode; children: ReactNode }) {
  return (
    <div className={`flex min-w-0 items-start gap-3 border-l border-[var(--line)] py-4 pl-5 pr-4 first:border-l-0 max-[760px]:border-l-0 max-[760px]:border-t max-[760px]:first:border-t-0`}>
      <GlyphTile size={30}>{icon}</GlyphTile>
      <div className="flex min-w-0 flex-col gap-1.5">
        <span className="text-[13.5px] text-[var(--ink-2)]">{title}</span>
        {children}
      </div>
    </div>
  );
}

export function ServerHero(props: HeroProps) {
  const { disks, map, backups, checkedAt } = props;
  const totals = serverTotals(disks, map);
  const free = Math.max(0, totals.total - totals.used);
  const places = wherePlaces(map, formatBytes);
  const missed = props.uncovered ?? unprotectedPlaces(map);
  // The nav counts every disk Yard manages; the size above counts the ones it can measure. Say what the difference is.
  const left = disks.filter((d) => d.role !== 'ignored' && !d.new && !countedDisks([d]).length);
  // Say each disk the size leaves out, by name and why, so the number and the drawn disks agree without a riddle.
  const fresh = disks.filter((d) => d.new && d.role !== 'ignored');
  const named = (d: (typeof disks)[number]) => `${formatBytes(d.usage?.size ?? d.size ?? 0)} ${d.name || 'disk'}`.trim();
  const uncounted = [
    ...left.map((d) => `${named(d)} is not counted: Yard cannot read it right now`),
    ...fresh.map((d) => `the new ${formatBytes(d.usage?.size ?? d.size ?? 0)} disk is not set up yet`),
  ].join(' · ');
  const backupDisks = (map?.disks ?? []).filter((d) => d.role === 'backup');
  const hold = backupHold(
    backupDisks.map((d) => d.serial),
    backups,
  );
  const lastRun = hold?.last?.finishedAt ? formatDateTime(hold.last.finishedAt) : '';
  return (
    <section aria-label="This server’s disks" className="flex flex-col overflow-hidden rounded-[24px] border border-[var(--line)] bg-[var(--paper)] shadow-[var(--card)]" data-testid="server-hero">
      <div className="flex flex-wrap items-center gap-6 px-7 pb-[22px] pt-[26px]">
        <div className="flex min-w-[240px] flex-[1_1_260px] flex-col gap-2">
          <Kicker>This server</Kicker>
          <h2 className="text-[36px] font-bold leading-[1.05] tracking-[-0.03em] text-[var(--ink)]">
            {totals.disks > 0 ? `${formatBytes(totals.total)} on ${totals.disks} ${totals.disks === 1 ? 'disk' : 'disks'}` : 'No disks yet'}
          </h2>
          {totals.disks > 0 ? (
            <span className="text-sm text-[var(--ink-2)]">
              <b className="font-semibold text-[var(--ink)]">{formatBytes(free)} free</b>
              {uncounted ? ` · ${uncounted}` : ''}
              {checkedAt && agoText(checkedAt) ? ` · checked ${agoText(checkedAt)}` : ''}
            </span>
          ) : null}
        </div>
        <Shelf disks={disks} map={map} selected={props.selected} onSelect={props.onSelect} onSetup={props.onSetup} />
      </div>
      {totals.disks > 0 ? (
        <div className="flex flex-col gap-3 border-t border-[var(--line)] px-7 pb-[22px] pt-5">
          <span className="text-[13px] text-[var(--ink-2)]">
            <b className="font-semibold text-[var(--ink)]">{formatBytes(totals.used)} used</b> of {formatBytes(totals.total)}
          </span>
          <SpaceBar segments={totals.segments} total={totals.total} height={14} label="Space used on all disks" />
          <SpaceLegend segments={totals.segments} total={totals.total} />
        </div>
      ) : null}
      {map ? (
        <div className="grid grid-cols-3 border-t border-[var(--line)] bg-[var(--paper-2)] max-[760px]:grid-cols-1" data-testid="where-new">
          <WhereCell icon={<Database className="h-[18px] w-[18px] text-[var(--ink-2)]" />} title={places.appData.names.length ? <>New app data goes to <Names names={places.appData.names} /></> : 'No disk takes new app data'}>
            <span className="text-[12.5px] text-[var(--ink-2)]">{places.appData.detail}</span>
            <Backed place={places.appData} />
          </WhereCell>
          <WhereCell icon={<Folder className="h-[18px] w-[18px] text-[var(--ink-2)]" />} title={places.files.names.length ? <>New files go to <Names names={places.files.names} /></> : 'No disk takes new files'}>
            <span className="text-[12.5px] text-[var(--ink-2)]">{places.files.detail}</span>
            <Backed place={places.files} />
          </WhereCell>
          <WhereCell icon={<Archive className="h-[18px] w-[18px] text-[var(--ink-2)]" />} title={backupDisks.length ? <>Backups go to <Names names={backupDisks.map((d) => d.name)} /></> : 'No disk holds backups'}>
            {hold ? (
              <span className="text-[12.5px] text-[var(--ink-2)]">
                {[lastRun ? `Last ${lastRun}` : 'Not run yet', `${hold.snapshots} ${hold.snapshots === 1 ? 'snapshot' : 'snapshots'}`].join(' · ')}
              </span>
            ) : null}
            <span className="inline-flex flex-wrap items-center gap-x-2.5">
              {missed === 0 ? (
                <StatusWord tone="ok">Everything is backed up</StatusWord>
              ) : (
                <>
                  <StatusWord tone="warn">{placesNotBackedUp(missed)}</StatusWord>
                  <AppLink href="/backups" className="rounded-sm text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                    Review
                  </AppLink>
                </>
              )}
            </span>
          </WhereCell>
        </div>
      ) : null}
    </section>
  );
}
