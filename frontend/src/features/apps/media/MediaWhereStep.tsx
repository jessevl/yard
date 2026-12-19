/**
 * @file MediaWhereStep.tsx
 * @description The Where step of the media setup, in two plain parts. FILES (the media library and the downloads, which take the space): the disks as radio cards with their free space of the total, the ones that cannot be chosen dimmed with the reason, the downloads-to-library picture, and warnings when the chosen disk is small or is the App data disk. APP DATA (each app's settings and database, small): where it goes, read-only here (Storage sets the App data disk), with its free space. The radios are real inputs, so the arrow keys move between them.
 * Used by: MediaSetupSheet.
 */
import { useId } from 'react';
import type { MapDisk } from '@/api';
import { AlertTriangle, Folder } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useDiskKind } from '@/ui/moves/diskText';
import { DiskSpacePill, MapDiskJar } from '@/ui/moves/diskParts';
import { KindTag } from '@/ui/space/KindTag';
import { filesWarnings, type MediaDiskChoice } from './mediaDisks';

interface Props {
  choices: readonly MediaDiskChoice[];
  selected: string;
  onPick: (serial: string) => void;
  /** The disk that holds the apps' settings (App data), when the map knows it. */
  appDisk: MapDisk | undefined;
  /** Its name when the map does not list it. */
  stateName: string;
}

function DiskCard({ choice, group, checked, onPick }: { choice: MediaDiskChoice; group: string; checked: boolean; onPick: () => void }) {
  const { disk, reason } = choice;
  const kind = useDiskKind(disk.serial);
  return (
    <label
      className={`flex min-w-0 flex-wrap items-center gap-3 rounded-2xl border px-3 py-2.5 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-[var(--coral-line)] ${
        checked ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)]'
      } ${reason ? 'opacity-60' : 'cursor-pointer hover:bg-[var(--hover)]'}`}
    >
      <input type="radio" name={group} className="sr-only" checked={checked} disabled={!!reason} onChange={onPick} aria-label={disk.name} />
      <MapDiskJar disk={disk} size={30} />
      <span className="flex min-w-0 flex-[1_1_160px] flex-col gap-1">
        <b className="truncate text-sm font-semibold text-[var(--ink)]">{disk.name}</b>
        {reason ? (
          <span className="text-[12.5px] text-[var(--ink-2)]">{reason}</span>
        ) : (
          <span className="flex flex-wrap items-center gap-1.5">
            {disk.use.includes('apps') ? <KindTag kind="appData">App data</KindTag> : null}
            {disk.use.includes('files') ? <KindTag kind="files">Files</KindTag> : null}
            <span className="text-[12.5px] text-[var(--ink-2)]">
              {formatBytes(disk.free)} free of {formatBytes(disk.bytes)}
            </span>
            {kind ? <span className="text-[12.5px] text-[var(--ink-2)]">{kind}</span> : null}
          </span>
        )}
      </span>
      {reason ? null : <DiskSpacePill disk={disk} />}
    </label>
  );
}

function Place({ title, path }: { title: string; path: string }) {
  return (
    <div className="min-w-0">
      <b className="flex items-center gap-1.5 text-[13px] font-semibold text-[var(--ink)]">
        <Folder className="h-4 w-4" aria-hidden="true" />
        {title}
      </b>
      <code className="font-mono text-[12px] text-[var(--ink-2)]">{path}</code>
    </div>
  );
}

export function MediaWhereStep({ choices, selected, onPick, appDisk, stateName }: Props) {
  const group = useId();
  const chosen: MapDisk | undefined = choices.find((c) => c.disk.serial === selected)?.disk;
  const warnings = filesWarnings(chosen, appDisk);
  return (
    <div className="flex flex-col gap-4">
      <section className="flex flex-col gap-2" aria-label="Files">
        <h4 className="text-[13.5px] font-semibold text-[var(--ink)]">Files</h4>
        <p className="text-[12.5px] text-[var(--ink-2)]">The films and series you keep and the downloads in progress. They take most of the space, so choose a disk with plenty of room.</p>
        {choices.length === 0 ? (
          <p className="text-[13px] text-[var(--ink-2)]">Yard has not read your disks yet.</p>
        ) : (
          <div role="radiogroup" aria-label="Disk for downloads and the library" className="flex flex-col gap-1.5">
            {choices.map((c) => (
              <DiskCard key={c.disk.serial} choice={c} group={group} checked={c.disk.serial === selected} onPick={() => onPick(c.disk.serial)} />
            ))}
          </div>
        )}
        {choices.length > 0 && !chosen ? <p className="text-[13px] text-[var(--ink-2)]">No disk is set up for files. Set one up on Disks first.</p> : null}
        {warnings.map((w) => (
          <p key={w} role="note" className="flex items-start gap-2.5 rounded-[var(--radius-list)] px-3 py-2.5 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
            <AlertTriangle className="mt-0.5 h-[18px] w-[18px] flex-shrink-0" aria-hidden="true" />
            {w}
          </p>
        ))}
        <div className="flex flex-col gap-2 rounded-[var(--radius-list)] bg-[var(--paper-2)] px-3.5 py-3" data-testid="media-layout">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <Place title="Downloads" path="media-stack/usenet" />
            <span aria-hidden="true" className="text-[var(--ink-2)]">
              →
            </span>
            <Place title="Library" path="media-stack/media" />
          </div>
          <p className="text-[12.5px] text-[var(--ink-2)]">
            {chosen ? `Both on ${chosen.name}` : 'Both on one disk'}, so a finished download moves into the library instantly, without a second copy.
          </p>
        </div>
      </section>
      <section className="flex flex-col gap-2" aria-label="App data">
        <h4 className="text-[13.5px] font-semibold text-[var(--ink)]">App data</h4>
        <p className="text-[12.5px] text-[var(--ink-2)]">
          Each app's settings and database. Small, and best on the system disk. Yard keeps them under the apps folder on <b>{appDisk?.name ?? stateName}</b>
          {appDisk ? ` (${formatBytes(appDisk.free)} free of ${formatBytes(appDisk.bytes)})` : ''}; the disk for it is chosen on Disks, and it can be moved later.
        </p>
      </section>
    </div>
  );
}
