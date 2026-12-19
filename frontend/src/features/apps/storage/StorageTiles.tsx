/**
 * @file StorageTiles.tsx
 * @description The Overview tab's two storage tiles: App data (settings and database) and Files (what people put in), each with its size, a bar of the disk it is on in the part's kind colour against the rest of the disk's use, where it is and what is free, its backup as a dot and a word, and a Move… button. While a move of the part runs, the tile shows it (from jar to jar, progress, time left, a link to Moves). After a move, the old-copy cards below offer to remove it or move back.
 * Used by: AppOverviewTab.
 */
import { useId } from 'react';
import type { App, Move } from '@/api';
import { formatBytes } from '@/lib/format';
import { aboutDuration, canRemoveSource, isOpen } from '@/lib/moveText';
import { sizeText } from '@/lib/storageMapText';
import { useMoves } from '@/lib/useMoves';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { Big, Kicker } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { MapDiskJar } from '@/ui/moves/diskParts';
import { useDiskKind } from '@/ui/moves/diskText';
import { OldCopyCard } from '@/ui/moves/OldCopyCard';
import { SpaceBar } from '@/ui/space/SpaceBar';
import type { SpaceSegment } from '@/ui/space/kinds';
import { AppLink } from '@frameer/shell/AppLink';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { backupWord, noMoveReason, type StoragePart, type StorageRole } from './appStorage';
import type { AppStorageView } from './useAppStorage';

const MOVE_KIND: Record<StorageRole, Move['kind']> = { data: 'app-state', files: 'app-files' };

/** "210 MB" as a big number and its unit; the words "Measuring" and the like have no unit. */
function bigSize(part: StoragePart) {
  const size = sizeText(part.bytes, part.state, part.error);
  const [value, unit] = part.bytes === null ? [size.text, undefined] : size.text.split(' ');
  return <Big value={value ?? '—'} unit={unit} />;
}

function Progress({ move, role }: { move: Move; role: StorageRole }) {
  const map = useStorageMapStore((s) => s.map);
  const from = map?.disks.find((d) => d.serial === move.sourceDisk);
  const to = map?.disks.find((d) => d.serial === move.destDisk);
  const percent = Math.min(100, Math.max(0, move.progress?.percent ?? 0));
  const total = move.plan?.bytes ?? 0;
  const eta = move.progress && move.progress.etaSeconds > 0 && move.state === 'running' ? ` · ${aboutDuration(move.progress.etaSeconds)} left` : '';
  const toName = to?.name ?? move.plan?.disks.find((d) => d.role === 'destination')?.name ?? 'the other disk';
  const label = role === 'files' ? 'Moving files' : 'Moving app data';
  return (
    <div className="flex flex-col gap-2" data-testid={`moving-${role}`}>
      <div className="flex items-center gap-2.5 text-[12.5px] text-[var(--ink-2)]">
        {from ? <MapDiskJar disk={from} size={22} /> : null}
        <span aria-hidden="true" className="text-[var(--ink-2)]">→</span>
        {to ? <MapDiskJar disk={to} size={22} /> : null}
        <span>
          Moving to <b className="font-semibold text-[var(--ink)]">{toName}</b>
        </span>
      </div>
      <div role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent} className="h-2 overflow-hidden rounded-full bg-[var(--paper-3)]">
        <i className="block h-full rounded-full bg-[var(--ink-2)]" style={{ width: `${percent}%` }} />
      </div>
      <div className="flex items-center gap-2 text-[12.5px] text-[var(--ink-2)]">
        <span>
          <b className="font-semibold text-[var(--ink)]">{percent}%</b>
          {move.progress && total > 0 ? ` · ${formatBytes(move.progress.bytes)} of ${formatBytes(total)}` : ''}
          {eta}
        </span>
        <span className="flex-1" />
        <AppLink href="/storage/moves" className="flex-shrink-0 rounded-md font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
          Moves
        </AppLink>
      </div>
    </div>
  );
}

function Where({ part }: { part: StoragePart }) {
  const kind = useDiskKind(part.disk?.serial);
  const disk = part.disk;
  // The unknown state keeps the height of the bar and its line, so the tile does not jump when the disk is read.
  if (!disk) return <span className="flex min-h-[34px] items-start text-[12.5px] text-[var(--ink-2)]">Where it is is not known yet</span>;
  const used = Math.max(0, disk.bytes - disk.free);
  const mine = Math.min(part.bytes ?? 0, used);
  const segments: SpaceSegment[] = [
    ...(mine > 0 ? [{ kind: part.role === 'files' ? ('files' as const) : ('appData' as const), label: part.role === 'files' ? 'Files' : 'App data', bytes: mine }] : []),
    { kind: 'other', label: 'Everything else', bytes: Math.max(0, used - mine) },
  ];
  return (
    <div className="flex flex-col gap-2">
      <SpaceBar segments={segments} total={disk.bytes} height={8} label={`${disk.name}: ${formatBytes(used)} of ${formatBytes(disk.bytes)} used`} />
      <span className="text-[12.5px] text-[var(--ink-2)]">
        On <b className="font-semibold text-[var(--ink)]">{disk.name}</b>
        {kind ? ` · ${kind}` : ''} · {formatBytes(disk.free)} free
        {part.inFolder ? <span data-testid="in-folder"> · in {part.inFolder}</span> : null}
      </span>
    </div>
  );
}

function Tile({ role, part, storage }: { role: StorageRole; part: StoragePart; storage: AppStorageView }) {
  const moves = useMoves();
  const running = (moves ?? []).find((m) => isOpen(m) && m.app === storage.appSlug && m.kind === MOVE_KIND[role]);
  const word = backupWord(part.backup);
  const targets = role === 'files' ? storage.filesTargets : storage.dataTargets;
  const reason = noMoveReason(role, part, targets, storage.labelled);
  const why = useId();
  const title = role === 'files' ? 'Files' : 'App data';
  return (
    <section aria-label={title} data-testid={`tile-${role}`} className="flex min-w-0 flex-col gap-2 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-4 pb-3 pt-4">
      <div className="flex h-[18px] min-w-0 items-center gap-2.5">
        <Kicker>{title}</Kicker>
        <span className="flex-1" />
        <span className="truncate text-[12.5px] text-[var(--ink-2)]">{role === 'files' ? 'What you put in' : 'Settings and database'}</span>
      </div>
      <div className="text-[26px] font-[650] leading-[30px] tabular-nums tracking-[-0.02em] text-[var(--ink)]" title={sizeText(part.bytes, part.state, part.error).title}>
        {bigSize(part)}
      </div>
      {running ? <Progress move={running} role={role} /> : <Where part={part} />}
      <div className="mt-0.5 flex min-h-10 flex-wrap items-center gap-x-2 gap-y-1 border-t border-[var(--line)] pt-2.5">
        {word ? <StatusWord tone={word.tone}>{word.text}</StatusWord> : null}
        {role === 'files' && part.backup === 'uncovered' ? (
          <AppLink href="/backups" className="rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
            Back up
          </AppLink>
        ) : null}
        <span className="flex-1" />
        <button type="button" className={`${OUTLINE_BUTTON} min-w-[88px]`} disabled={!!reason || !!running} title={reason ?? undefined} aria-describedby={reason ? why : undefined} onClick={() => storage.startMove(role)}>
          Move…
        </button>
        {reason ? (
          <span id={why} className="sr-only">
            {reason}
          </span>
        ) : null}
      </div>
    </section>
  );
}

/** The App data and Files tiles; an app with no files part shows only App data. */
export function StorageTiles({ storage }: { storage: AppStorageView }) {
  return (
    <>
      {storage.data ? <Tile role="data" part={storage.data} storage={storage} /> : null}
      {storage.files ? <Tile role="files" part={storage.files} storage={storage} /> : null}
    </>
  );
}

/** The old copy each finished move of this app left, when it can still be removed (the newest of each kind). */
export function OldCopies({ app }: { app: App }) {
  const moves = useMoves();
  const left = (moves ?? []).filter((m) => m.app === app.slug && (m.kind === 'app-files' || m.kind === 'app-state') && canRemoveSource(m));
  const newest = (kind: Move['kind']) => left.filter((m) => m.kind === kind).sort((a, b) => (b.finished ?? '').localeCompare(a.finished ?? ''))[0];
  const shown = [newest('app-state'), newest('app-files')].filter((m): m is Move => !!m);
  if (shown.length === 0) return null;
  return (
    <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(260px,1fr))]">
      {shown.map((m) => (
        <OldCopyCard key={m.id} move={m} appName={app.name} />
      ))}
    </div>
  );
}
