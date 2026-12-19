/**
 * @file DiskParts.tsx
 * @description What a disk card holds under its bar: the disk's parts in two columns grouped by kind (app data; apps' files; folders and shares; the rest), each row an icon, a name, a word for its backup state and a size. A row is a button that opens the part's panel; the current one carries coral. Moves that read from or write to the disk are rows of their own above the groups. Also the use switches of a disk.
 * Used by: DiskCard.
 */
import type { ReactNode } from 'react';
import type { Disk, DiskPurpose, MapDisk, MapPart, Move } from '@/api';
import { LineIcon } from '@/icons/LineIcon';
import { Folder, HardDrive, Share2 } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { moveDiskName, moveRowId, moveStatus, moveWhat } from '@/lib/moveText';
import { backupChip, partId, sizeText } from '@/lib/storageMapText';
import { useAppsStore } from '@/stores/appsStore';
import { AppIcon } from '@/ui/controls';
import { Meter } from '@/ui/Meter';
import { UseToggles } from '@/ui/UseToggles';
import { kindClass, type SpaceKind } from '@/ui/space/kinds';
import { bytesOf, groupParts } from './diskGroups';
import { StatusDotWord } from '@/ui/StatusDotWord';

/** The App data and Files switches of one disk. */
export function DiskUseToggles({ disk, onChange }: { disk: Disk; onChange: (use: DiskPurpose[]) => void }) {
  return <UseToggles use={disk.use} system={disk.role === 'system'} label={`What ${disk.name || 'this disk'} is for`} onChange={onChange} />;
}

const ROW = 'grid min-h-[42px] w-full grid-cols-[24px_minmax(0,1fr)_auto_minmax(64px,auto)] items-center gap-2.5 border-b border-[var(--line)] bg-transparent text-left text-[13.5px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] max-[480px]:grid-cols-[24px_minmax(0,1fr)_auto]';

/** The icon of a part: the app's own initials tile for an app, a neutral line icon for the rest. */
function PartIcon({ part }: { part: MapPart }) {
  const app = useAppsStore((s) => (part.kind === 'app' ? s.list?.apps.find((a) => a.slug === part.ref) : undefined));
  if (part.kind === 'app') return <AppIcon initials={app?.icon.initials ?? part.label.slice(0, 2)} hue={app?.icon.hue ?? 'gray'} size="sm" app={app ?? { slug: part.ref }} />;
  const Icon = part.kind === 'share' ? Share2 : part.kind === 'other' ? HardDrive : Folder;
  return <Icon className="h-5 w-5 justify-self-center text-[var(--ink-2)]" aria-hidden="true" />;
}

function PartRow({ disk, part, selected, onSelect }: { disk: MapDisk; part: MapPart; selected: boolean; onSelect: (id: string) => void }) {
  const id = partId(disk.serial, part);
  const chip = backupChip(part.backup.state);
  const size = sizeText(part.bytes, part.state, part.error);
  return (
    <li>
      <button type="button" aria-pressed={selected} onClick={() => onSelect(id)} className={`${ROW} rounded-md ${selected ? 'bg-[var(--coral-soft)] shadow-[inset_0_0_0_1px_var(--coral-line)]' : 'hover:bg-[var(--hover)]'}`}>
        <PartIcon part={part} />
        <span className="truncate font-[550] text-[var(--ink)]" title={part.label}>
          {part.inFolder ? `${part.label}’s files` : part.label}
          {part.kind === 'share' ? <small className="ml-1.5 text-[12.5px] font-normal text-[var(--ink-2)]">shared</small> : null}
          {part.inFolder ? <small className="ml-1.5 text-[12.5px] font-normal text-[var(--ink-2)]">in {part.inFolder.name}</small> : null}
        </span>
        <span className="flex justify-end max-[480px]:hidden">{chip ? <StatusDotWord status={chip} /> : null}</span>
        <span className="whitespace-nowrap text-right tabular-nums text-[var(--ink-2)]" title={size.title}>
          {size.text}
        </span>
      </button>
    </li>
  );
}

function Group({ kind, title, count, bytes, children, label }: { kind: SpaceKind; title: string; count: string; bytes?: number; children: ReactNode; label: string }) {
  return (
    <div className={`${kindClass(kind)} flex min-w-0 flex-col`}>
      <div className="flex items-center gap-2 border-b border-[var(--line)] pb-2 pt-1.5 text-[12.5px] text-[var(--ink-2)]">
        <span className="sp-sq" aria-hidden="true" />
        <b className="font-semibold text-[var(--ink)]">{title}</b>
        <span>{count}</span>
        <span className="flex-1" />
        {bytes === undefined ? null : <b className="tabular-nums font-semibold text-[var(--ink)]">{formatBytes(bytes)}</b>}
      </div>
      <ul aria-label={label} className="m-0 flex list-none flex-col p-0">
        {children}
      </ul>
    </div>
  );
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** A move that reads from or writes to this disk, as one row: "Moving in: Lighthouse files from system", a meter and its percentage. */
function MoveRow({ move, serial, selected, onSelect }: { move: Move; serial: string; selected: boolean; onSelect: () => void }) {
  const incoming = move.destDisk === serial;
  const status = moveStatus(move);
  const percent = move.progress?.percent ?? 0;
  const label = incoming ? `Moving in: ${moveWhat(move)} from ${moveDiskName(move, move.sourceDisk)}` : `Moving out: ${moveWhat(move)} to ${moveDiskName(move, move.destDisk)}`;
  const waiting = move.state === 'queued' || move.state === 'paused';
  return (
    <button
      type="button"
      aria-pressed={selected}
      aria-label={`${label}, ${status.label}${waiting ? '' : `, ${percent} percent`}`}
      onClick={onSelect}
      data-testid={`moving-${move.id}`}
      className={`grid min-h-10 w-full grid-cols-[24px_minmax(0,1fr)_8rem_3rem] items-center gap-2.5 rounded-[13px] border px-3 py-1.5 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] max-[480px]:grid-cols-[24px_minmax(0,1fr)_auto] ${selected ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper-2)]'}`}
    >
      <LineIcon name="move" size={18} className="flex-shrink-0" />
      <span className="truncate text-[var(--ink)]">{label}</span>
      {waiting ? (
        <span className="col-span-2 flex justify-end max-[480px]:col-span-1">
          <StatusDotWord status={status} />
        </span>
      ) : (
        <>
          <Meter percent={percent} label={`${label}, ${percent} percent`} className="max-[480px]:hidden" />
          <span className="text-right tabular-nums text-[var(--ink-2)]">{percent}%</span>
        </>
      )}
    </button>
  );
}

interface PartListProps {
  disk: MapDisk;
  selected: string | null;
  onSelect: (id: string) => void;
  /** Open moves on this disk, listed above the groups. */
  moves?: Move[];
}

export function PartList({ disk, selected, onSelect, moves = [] }: PartListProps) {
  const groups = groupParts(disk);
  const empty = disk.parts.length === 0 && moves.length === 0;
  const rows = (parts: readonly MapPart[]) => parts.map((part) => <PartRow key={partId(disk.serial, part)} disk={disk} part={part} selected={partId(disk.serial, part) === selected} onSelect={onSelect} />);
  if (empty) return <p className="text-xs text-[var(--ink-2)]">Nothing Yard manages is on this disk yet.</p>;
  return (
    <div className="flex flex-col gap-3">
      {moves.length > 0 ? (
        <ul aria-label={`Moves on ${disk.name}`} className="m-0 flex list-none flex-col gap-1.5 p-0">
          {moves.map((move) => (
            <li key={move.id}>
              <MoveRow move={move} serial={disk.serial} selected={moveRowId(move.id) === selected} onSelect={() => onSelect(moveRowId(move.id))} />
            </li>
          ))}
        </ul>
      ) : null}
      <div className="grid grid-cols-1 gap-x-7 gap-y-2.5 @[760px]:grid-cols-2">
        {groups.appData.length > 0 ? (
          <Group kind="appData" title="App data" count={plural(groups.appData.length, 'app', 'apps')} bytes={bytesOf(groups.appData)} label={`App data on ${disk.name}`}>
            {rows(groups.appData)}
          </Group>
        ) : null}
        {groups.appFiles.length > 0 ? (
          <Group kind="files" title="Apps’ files" count={plural(groups.appFiles.length, 'app', 'apps')} bytes={bytesOf(groups.appFiles)} label={`Apps’ files on ${disk.name}`}>
            {rows(groups.appFiles)}
          </Group>
        ) : null}
        {groups.folders.length > 0 ? (
          <Group kind="files" title="Folders and shares" count={String(groups.folders.length)} bytes={bytesOf(groups.folders)} label={`Folders and shares on ${disk.name}`}>
            {rows(groups.folders)}
          </Group>
        ) : null}
        {groups.inFolders.length > 0 ? (
          <Group kind="files" title="Apps’ files in folders" count={plural(groups.inFolders.length, 'app', 'apps')} label={`Apps’ files in folders on ${disk.name}`}>
            {rows(groups.inFolders)}
          </Group>
        ) : null}
        {groups.other.length > 0 ? (
          <ul aria-label={`Other on ${disk.name}`} className="m-0 flex list-none flex-col p-0">
            {rows(groups.other)}
          </ul>
        ) : null}
      </div>
    </div>
  );
}
