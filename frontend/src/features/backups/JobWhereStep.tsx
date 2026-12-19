/**
 * @file JobWhereStep.tsx
 * @description The Where step of New backup: each destination as a check card (a jar for a disk with its SpacePill of free room, a glyph for the rest, a status word when it cannot be reached now) and, when a chosen destination is failing, a warning that the backup is created anyway and copies once it works.
 * Used by: JobEditor.
 */
import type { Destination, StorageMap } from '@/api';
import { AlertTriangle } from '@/icons/chrome';
import { isOffsite, reachStatus } from '@/lib/backupText';
import { FilesystemJar } from '@/pictures/jars';
import { SpacePill } from '@/ui/space/SpacePill';
import { segmentsOfDisk } from '@/ui/space/kinds';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { destinationDisk, toneOfStatus } from './backupViews';
import { DESTINATION_ICON } from './destinationKinds';

const KIND_WORDS = { usb: 'USB disk', local: 'A folder here', s3: 'Off-site', sftp: 'Off-site', azure: 'Off-site' } as const;

interface Props {
  destinations: readonly Destination[];
  chosen: readonly string[];
  map: StorageMap | null;
  onToggle: (id: string, on: boolean) => void;
}

export function JobWhereStep({ destinations, chosen, map, onToggle }: Props) {
  const failing = destinations.filter((d) => chosen.includes(d.id) && !d.available && d.kind !== 'usb');
  return (
    <div className="flex flex-col gap-2.5">
      {destinations.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">Add a destination first.</p> : null}
      {destinations.map((d) => {
        const on = chosen.includes(d.id);
        const disk = destinationDisk(map, d);
        const Icon = DESTINATION_ICON[d.kind];
        const status = reachStatus(d);
        return (
          <label
            key={d.id}
            htmlFor={`dest-${d.id}`}
            className={`flex min-w-0 cursor-pointer flex-wrap items-center gap-3 rounded-2xl border px-3.5 py-3 ${on ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)] hover:bg-[var(--hover)]'}`}
          >
            <input id={`dest-${d.id}`} type="checkbox" checked={on} onChange={(e) => onToggle(d.id, e.target.checked)} className="h-4 w-4 accent-[var(--coral-strong)]" />
            {disk ? (
              <FilesystemJar used={Math.max(0, disk.bytes - disk.free)} total={disk.bytes} layers={segmentsOfDisk(disk).map((s) => ({ kind: s.kind, percent: (s.bytes / disk.bytes) * 100 }))} />
            ) : (
              <GlyphTile size={30}>
                <Icon className="h-4 w-4" />
              </GlyphTile>
            )}
            <span className="min-w-0 flex-[1_1_160px]">
              <span className="block truncate text-[13.5px] font-[650] text-[var(--ink)]">{d.name}</span>
              <span className="block truncate text-xs text-[var(--ink-2)]">
                {KIND_WORDS[d.kind]}
                {isOffsite(d.kind) ? ' · encrypted with your recovery key' : ''}
              </span>
            </span>
            {disk ? <SpacePill segments={segmentsOfDisk(disk)} total={disk.bytes} /> : null}
            {!d.available ? <StatusWord tone={toneOfStatus(status)}>{d.kind === 'usb' ? status.label : 'Can’t sign in'}</StatusWord> : null}
          </label>
        );
      })}
      {failing.length > 0 ? (
        <p role="note" className="flex items-start gap-2.5 rounded-2xl px-3.5 py-3 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
          <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
          <span>
            {failing.map((d) => d.name).join(' and ')} can’t be reached right now. The backup is created anyway and copies once {failing.length === 1 ? 'it works' : 'they work'}.
          </span>
        </p>
      ) : null}
    </div>
  );
}
