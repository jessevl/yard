/**
 * @file DiskCard.tsx
 * @description One disk as a card: its small jar, name, a status word with the model and kind, the uses button (opens the switches that say what the disk is for), the space pill and a chevron that opens the disk's panel; a bar of what is on it, and its parts in two columns by kind. A disk that is not attached or ejected is a quieter card with its last-known use. A backup disk says what it holds and offers Open Backups. The selected card is the current item, so it carries coral.
 * Used by: the Disks screen.
 */
import { useState } from 'react';
import type { Disk, DiskPurpose, MapDisk, Move } from '@/api';
import { ChevronRight, Loader2 } from '@/icons/chrome';
import { formatBytes, formatDateTime } from '@/lib/format';
import { purposeWords } from '@/lib/storageMapText';
import { DiskJar } from '@/pictures/jars';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { SpaceBar } from '@/ui/space/SpaceBar';
import { SpacePill } from '@/ui/space/SpacePill';
import { KindTag } from '@/ui/space/KindTag';
import type { SpaceKind } from '@/ui/space/kinds';
import { AppLink } from '@frameer/shell/AppLink';
import { layersOf, segmentsFor, type BackupHold } from './diskGroups';
import { DiskUseToggles, PartList } from './DiskParts';
import { diskStatus, diskTitle } from './diskText';
import { StatusDotWord } from '@/ui/StatusDotWord';
import type { Status } from '@/ui/status';

interface DiskCardProps {
  disk: Disk;
  selected: boolean;
  onSelect: () => void;
  /** This disk's entry of the storage map; without it the card shows the plain bar. */
  map?: MapDisk;
  selectedPart?: string | null;
  onSelectPart?: (id: string) => void;
  onUse?: (use: DiskPurpose[]) => void;
  /** The API's refusal of the last change of use, in plain words. */
  useError?: string;
  /** What the change did to where apps live ("New apps go there only once moved"), in plain words. */
  useNote?: string;
  /** The moves still to finish on this disk; each is a row of the parts list. */
  moves?: Move[];
  /** What a backup disk holds, from the Backups API. */
  held?: BackupHold | null;
}

/** The kinds a disk is for, as tags. */
function useKinds(disk: Disk): SpaceKind[] {
  if (disk.role === 'backup') return ['backups'];
  const kinds: SpaceKind[] = [];
  if (disk.use.includes('apps')) kinds.push('appData');
  if (disk.use.includes('files')) kinds.push('files');
  return kinds;
}

const KIND_WORD: Record<SpaceKind, string> = { appData: 'App data', files: 'Files', backups: 'Backups', other: 'Other' };

/** What the header's status word says: a finding's own title when SMART is watching, else the disk's state. */
function headStatus(disk: Disk): Status {
  const status = diskStatus(disk);
  const finding = disk.findings?.[0];
  return finding && (status.tone === 'warn' || status.tone === 'bad') ? { ...status, label: finding.title } : status;
}

function HoldLine({ disk, held }: { disk: Disk; held?: BackupHold | null }) {
  const last = held?.last;
  const when = last?.finishedAt ? formatDateTime(last.finishedAt) : '';
  return (
    <div className="flex flex-wrap items-center gap-3.5 px-[18px] pb-[18px]">
      <span className="min-w-[260px] flex-1 text-[13.5px] text-[var(--ink-2)]">
        Holds Yard’s backups
        {held ? (
          <>
            : <b className="font-semibold text-[var(--ink)]">{held.snapshots === 1 ? '1 snapshot' : `${held.snapshots} snapshots`}</b>
            {when ? `. The last ran ${when}${last && last.changedBytes > 0 ? ` and added ${formatBytes(last.changedBytes)}` : ''}.` : '. It has not run yet.'}
          </>
        ) : (
          <>
            {disk.usage ? `: ${formatBytes(disk.usage.used)} used.` : '.'}
          </>
        )}
      </span>
      <AppLink href="/backups" className={OUTLINE_BUTTON}>
        Open Backups
      </AppLink>
    </div>
  );
}

export function DiskCard({ disk, selected, onSelect, map, selectedPart = null, onSelectPart, onUse, useError, useNote, moves, held }: DiskCardProps) {
  const [changing, setChanging] = useState(false);
  const title = diskTitle(disk);
  const quiet = !disk.attached || disk.ejected;
  const backup = disk.role === 'backup';
  const mounted = disk.attached && disk.mounted && !disk.ejected && !disk.new;
  const mapped = !backup && mounted && map && onSelectPart ? { map, select: onSelectPart } : null;
  const segments = segmentsFor(disk, map);
  const total = map?.bytes && map.bytes > 0 ? map.bytes : (disk.usage?.size ?? disk.size);
  const used = disk.usage?.used ?? segments.reduce((n, s) => n + s.bytes, 0);
  const kinds = useKinds(disk);
  const canChange = (disk.role === 'system' || disk.role === 'data') && mounted && !!onUse;
  const sub = [disk.model, disk.attached ? disk.kind : 'Not attached'].filter(Boolean).join(' · ');
  const note = !disk.attached && disk.lastSeen ? `Seen ${new Date(disk.lastSeen).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })}` : '';

  return (
    <section
      aria-label={title}
      data-testid={`disk-${disk.serial}`}
      className={`@container flex min-w-0 flex-col overflow-hidden rounded-[22px] border shadow-[var(--card)] ${selected ? 'border-[var(--coral-line)] shadow-[inset_0_0_0_1px_var(--coral-line)]' : 'border-[var(--line)]'} ${quiet ? 'bg-[var(--paper-2)]' : 'bg-[var(--paper)]'}`}
    >
      <div className="flex flex-wrap items-center gap-3.5 py-4 pl-[18px] pr-3.5">
        <div className="flex min-w-0 flex-[1_1_260px] items-center gap-3.5">
          <DiskJar disk={disk} size={38} layers={layersOf(map)} />
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <b title={title} className="truncate text-[17px] font-[650] tracking-[-0.015em] text-[var(--ink)]">{title}</b>
            <span className="flex min-w-0 items-center gap-2 text-[12.5px] text-[var(--ink-2)]">
              <StatusDotWord status={headStatus(disk)} />
              <span className="truncate">· {sub}</span>
            </span>
          </div>
        </div>
        {/* The right side wraps as one group, so the chevron never drops alone. */}
        <div className="ml-auto flex flex-shrink-0 items-center gap-3.5">
          {kinds.length > 0 ? (
            canChange ? (
              <button
                type="button"
                aria-expanded={changing}
                aria-label={`${title} is for ${purposeWords(disk.use).toLowerCase()}. Change`}
                onClick={() => setChanging(!changing)}
                className="inline-flex h-[30px] items-center gap-1.5 rounded-full border border-[var(--line-2)] bg-[var(--paper)] pl-1 pr-2.5 hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
              >
                {kinds.map((k) => (
                  <KindTag key={k} kind={k}>
                    {KIND_WORD[k]}
                  </KindTag>
                ))}
                <ChevronRight className={`h-3.5 w-3.5 text-[var(--ink-2)] ${changing ? '-rotate-90' : 'rotate-90'}`} aria-hidden="true" />
              </button>
            ) : (
              <span className="inline-flex items-center gap-1.5">
                {kinds.map((k) => (
                  <KindTag key={k} kind={k}>
                    {KIND_WORD[k]}
                  </KindTag>
                ))}
              </span>
            )
          ) : null}
          {total > 0 && !quiet ? <SpacePill segments={segments} total={total} /> : null}
          <button
            type="button"
            onClick={onSelect}
            aria-pressed={selected}
            aria-label={`Details of ${title}`}
            className="grid h-9 w-9 flex-shrink-0 place-items-center rounded-full text-[var(--ink-2)] hover:bg-[var(--hover)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] aria-pressed:bg-[var(--coral-soft)] aria-pressed:text-[var(--coral-ink)]"
          >
            <ChevronRight className="h-[18px] w-[18px]" aria-hidden="true" />
          </button>
        </div>
      </div>
      {changing && canChange ? (
        <div className="flex flex-col gap-2 px-[18px] pb-3">
          <DiskUseToggles disk={disk} onChange={onUse} />
        </div>
      ) : null}
      {useError || useNote ? (
        <div className="flex flex-col gap-2 px-[18px] pb-3">
          {useError ? <ErrorLine message={useError} /> : null}
          {useNote ? (
            <p role="status" data-testid="use-note" className="text-[12.5px] text-[var(--ink-2)]">
              {useNote}
            </p>
          ) : null}
        </div>
      ) : null}
      {backup && mounted ? (
        <HoldLine disk={disk} held={held} />
      ) : (
        <div className="flex flex-col gap-3.5 px-[18px] pb-[18px] pt-1">
          {total > 0 ? (
            <div className="flex items-center gap-3.5">
              <SpaceBar segments={segments} total={total} height={8} label={`${title}, ${Math.round((used / total) * 100)} percent used`} className="flex-1" />
              <span className="whitespace-nowrap text-xs tabular-nums text-[var(--ink-2)]">
                {formatBytes(used)} used{quiet ? ' at last use' : ''}
              </span>
            </div>
          ) : null}
          {mapped ? <PartList disk={mapped.map} selected={selectedPart} onSelect={mapped.select} moves={moves} /> : null}
          {!mapped && (note || disk.job) ? (
            <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-xs text-[var(--ink-2)]">
              {note ? <span>{note}</span> : null}
              {disk.job ? (
                <span className="inline-flex items-center gap-1 text-[var(--ink)]" role="status">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
                  Working…
                </span>
              ) : null}
            </div>
          ) : null}
          {mapped && disk.job ? (
            <span className="inline-flex items-center gap-1 text-xs text-[var(--ink)]" role="status">
              <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
              Working…
            </span>
          ) : null}
        </div>
      )}
    </section>
  );
}
