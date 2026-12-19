/**
 * @file DestinationCard.tsx
 * @description One destination as a card: a local disk shows its jar, a SpaceBar and the snapshot count; a remote one a glyph, what is stored and its last copy. Both have a status word under the name, so the name is never cut (a USB disk that is not attached says so and that Yard catches up when it is back), the last integrity check and, where it helps, Fix and Test, or Start again when its backups were deleted outside Yard. The name is a button that opens the destination's side panel, as does a click on the card; Check now, Change and Remove live in the panel and the "…" menu.
 * Used by: the Backups and Destinations pages.
 */
import type { MouseEvent } from 'react';
import type { Destination, JobDestinationStatus } from '@/api';
import { FilesystemJar } from '@/pictures/jars';
import { formatBytes, formatDateTime } from '@/lib/format';
import { useStorageMap } from '@/lib/useStorageMap';
import { useBackupsStore } from '@/stores/backupsStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { RowMenu } from '@/ui/RowMenu';
import { SpaceBar } from '@/ui/space/SpaceBar';
import { segmentsOfDisk } from '@/ui/space/kinds';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { checkFailed, checkText, isOffsite, reachStatus } from '@/lib/backupText';
import { destinationDisk, toneOfStatus } from './backupViews';
import { DESTINATION_ICON } from './destinationKinds';
import { StartAgain } from './StartAgain';

interface Props {
  destination: Destination;
  /** The runs of every backup, to say when a copy last arrived here and how many backups write here. */
  places?: readonly JobDestinationStatus[];
  selected?: boolean;
  onOpen: () => void;
  onEdit: () => void;
  onCheck: () => void;
  onRemove: () => void;
}

const KIND_WORDS = { usb: 'USB disk', local: 'A folder here', s3: 'Object storage', sftp: 'SFTP server', azure: 'Azure Blob Storage' } as const;

export function DestinationCard({ destination: d, places = [], selected = false, onOpen, onEdit, onCheck, onRemove }: Props) {
  const { map } = useStorageMap();
  const Icon = DESTINATION_ICON[d.kind];
  const status = reachStatus(d);
  const disk = destinationDisk(map, d);
  const lastCheckBad = checkFailed(d);
  const lastCopy = places
    .filter((p) => p.destination === d.id && p.lastSuccess)
    .map((p) => p.lastSuccess?.finishedAt ?? '')
    .sort()
    .pop();
  const click = (event: MouseEvent) => {
    if (event.target instanceof Element && event.target.closest('button, a, [role="menu"]')) return;
    onOpen();
  };
  const needsFix = !d.available && d.kind !== 'usb' && !d.gone;
  const offsite = isOffsite(d.kind);
  const kindLine = [KIND_WORDS[d.kind], offsite ? 'off-site' : '', d.ownPassword || offsite ? 'encrypted' : ''].filter(Boolean).join(' · ');

  return (
    <section
      className={`flex min-w-0 cursor-pointer flex-col gap-3 rounded-[var(--radius-list)] border bg-[var(--paper)] p-4 hover:bg-[var(--hover)] ${selected ? 'border-[var(--coral-line)] ring-1 ring-[var(--coral-line)]' : 'border-[var(--line)]'}`}
      aria-label={d.name}
      onClick={click}
    >
      <div className="flex items-start gap-3">
        {disk ? (
          <FilesystemJar used={Math.max(0, disk.bytes - disk.free)} total={disk.bytes} layers={segmentsOfDisk(disk).map((s) => ({ kind: s.kind, percent: (s.bytes / disk.bytes) * 100 }))} />
        ) : (
          <GlyphTile size={40}>
            <Icon className="h-5 w-5" />
          </GlyphTile>
        )}
        <div className="min-w-0 flex-1">
          <h3 className="break-words text-[15px] font-[650] text-[var(--ink)]">
            <button
              type="button"
              onClick={onOpen}
              className="max-w-full break-words rounded-sm text-left hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
            >
              {d.name}
            </button>
          </h3>
          <p className="text-[12.5px] text-[var(--ink-2)]">{kindLine}</p>
          <div className="mt-1 text-[12.5px]">
            <StatusWord tone={toneOfStatus(status)}>{status.label}</StatusWord>
          </div>
        </div>
        <RowMenu
          label={`${d.name} actions`}
          items={[
            { label: 'Open', onSelect: onOpen },
            { label: 'Check now', onSelect: onCheck, disabled: !d.available },
            { label: 'Change', onSelect: onEdit },
            { label: 'Remove…', danger: true, onSelect: onRemove },
          ]}
        />
      </div>
      {disk ? <SpaceBar segments={segmentsOfDisk(disk)} total={disk.bytes} label={`Space on ${d.name}`} /> : null}
      <p className="flex flex-wrap justify-between gap-x-3 text-[12.5px] tabular-nums text-[var(--ink-2)]">
        <span>
          {d.usage ? (
            <>
              <b className="font-[650] text-[var(--ink)]">{formatBytes(d.usage.bytes)}</b> {offsite ? 'stored' : `· ${d.usage.snapshots} snapshots`}
              {lastCopy && offsite ? ` · last copy ${formatDateTime(lastCopy)}` : ''}
            </>
          ) : (
            'Nothing stored yet'
          )}
        </span>
        {disk ? <span>{formatBytes(disk.free)} free</span> : null}
      </p>
      {!d.available && d.reason ? <p className="text-[12.5px] text-[var(--ink)]">{d.reason}</p> : null}
      {d.kind === 'usb' && !d.available ? <p className="text-[12.5px] text-[var(--ink-2)]">Plug it in and Yard catches up on missed runs.</p> : null}
      <p className="text-[12.5px] text-[var(--ink-2)]">
        {d.lastCheck ? <span style={lastCheckBad ? { color: 'var(--hue-red-ink)' } : undefined}>{checkText(d)}</span> : <StatusWord tone="quiet">Not checked yet</StatusWord>}
        {d.jobs > 0 ? ` · ${d.jobs} ${d.jobs === 1 ? 'backup writes' : 'backups write'} here` : ''}
      </p>
      {d.gone ? <StartAgain destination={d} short /> : null}
      {needsFix || (offsite && !d.gone) ? (
        <div className="flex flex-wrap gap-2">
          {needsFix ? (
            <button type="button" className={OUTLINE_BUTTON} onClick={onEdit} aria-label={`Fix ${d.name}`}>
              Fix
            </button>
          ) : null}
          <button
            type="button"
            className={needsFix ? 'inline-flex h-8 items-center rounded-full px-3 text-[13px] font-medium text-[var(--ink)] hover:bg-[var(--hover)]' : OUTLINE_BUTTON}
            onClick={() => void useBackupsStore.getState().testDestination(d.id)}
            aria-label={`Test ${d.name}`}
          >
            Test
          </button>
        </div>
      ) : null}
    </section>
  );
}
