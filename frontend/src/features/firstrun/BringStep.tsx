/**
 * @file BringStep.tsx
 * @description Wizard step 4, Bring data in (skippable): for each disk that was kept with files and is mounted, its top-level folders from the browse endpoint (names; each folder's size comes from the moves plan, counted one folder at a time while the person chooses, and "Copy" reuses those plans), each with a tick box and a destination menu: to a new folder, for Drift, or to the media library. "Copy" plans a copy-in per ticked folder and, only when every plan passes, starts them all; they carry on after setup (one move per disk, the rest wait). Nothing is copied from the disk's own side: the source is never changed.
 * Used by: SetupWizard.
 */
import { useEffect, useMemo, useState } from 'react';
import { browseDisk, disksClient, requestErrorMessage, startMove, type BrowseFolder, type Move, type SetupDisk } from '@/api';
import { Folder } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useMovesStore } from '@/stores/movesStore';
import { useWizardStore } from '@/stores/wizardStore';
import { InstallRsync } from '@/ui/moves/InstallRsync';
import { INPUT_CLASS } from '@/ui/fields';
import { StepActions, StepFrame } from './StepFrame';
import { DESTINATIONS, receivingDisk, sourceDisks, type Destination } from './bringPlan';
import { folderKey, useFolderSizes, type FolderSize } from './useFolderSizes';

interface Source {
  disk: SetupDisk;
  target: SetupDisk | null;
  folders: BrowseFolder[];
  error: string | null;
}

const key = folderKey;

/** A folder's size once counted; while counting or when the plan gave none, the entries inside. */
function sizeWords(size: FolderSize | undefined, entries: number): string {
  if (typeof size === 'number') return formatBytes(size);
  if (size === 'counting') return 'Counting…';
  return `${entries.toLocaleString('en-GB')} items`;
}

export function BringStep({ onDone, onSkip }: { onDone: () => void; onSkip: () => void }) {
  const mark = useWizardStore((s) => s.mark);
  const [sources, setSources] = useState<Source[] | null>(null);
  const [ticked, setTicked] = useState<Record<string, Destination>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [problems, setProblems] = useState<string[]>([]);
  const [rsyncMissing, setRsyncMissing] = useState(false);

  useEffect(() => {
    let live = true;
    void (async () => {
      try {
        const all = (await disksClient().list()) ?? [];
        const found = await Promise.all(
          sourceDisks(all).map(async (disk): Promise<Source> => {
            const target = receivingDisk(all, disk);
            try {
              return { disk, target, folders: (await browseDisk(disk.id)).folders, error: null };
            } catch (reason) {
              return { disk, target, folders: [], error: requestErrorMessage(reason, `Yard could not read the folders of ${disk.name}.`) };
            }
          }),
        );
        if (live) setSources(found);
      } catch (reason) {
        if (live) {
          setSources([]);
          setError(requestErrorMessage(reason, 'Yard could not read the disks.'));
        }
      }
    })();
    return () => {
      live = false;
    };
  }, []);

  const count = Object.keys(ticked).length;
  const usable = useMemo(() => (sources ?? []).filter((s) => s.target && s.folders.length > 0), [sources]);
  const { sizes, planOnce } = useFolderSizes(usable);

  const toggle = (id: string, on: boolean) =>
    setTicked((current) => {
      const next = { ...current };
      if (on) next[id] = next[id] ?? 'folder';
      else delete next[id];
      return next;
    });

  const copy = async () => {
    setBusy(true);
    setError(null);
    setProblems([]);
    setRsyncMissing(false);
    try {
      // Plan every folder first: nothing starts unless every plan passes, so a person never gets half of what they asked for without knowing.
      const planned: Move[] = [];
      const found: string[] = [];
      let missing = false;
      for (const source of usable) {
        for (const folder of source.folders) {
          const destination = ticked[key(source.disk.id, folder.name)];
          if (!destination || !source.target) continue;
          const move = await planOnce(source.disk, folder.name, destination, source.target);
          planned.push(move);
          if (move.plan?.rsyncMissing) {
            // One plain line for a missing rsync, not one per folder.
            if (!missing) found.push(move.plan.problems[0] ?? 'rsync is not installed on this server.');
            missing = true;
          } else if (!move.plan?.ok) found.push(...(move.plan?.problems ?? [`${folder.name} could not be planned.`]).map((p) => `${folder.name}: ${p}`));
        }
      }
      setRsyncMissing(missing);
      if (found.length > 0) {
        setProblems(found);
        return;
      }
      for (const move of planned) useMovesStore.getState().apply(await startMove(move.id));
      await mark('bring', 'done');
      onDone();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not start the copies.'));
    } finally {
      setBusy(false);
    }
  };

  if (sources === null) {
    return (
      <StepFrame title="Bring in files from a disk" intro="Yard is looking at the disks you kept.">
        <p role="status" className="text-[13.5px] text-[var(--ink-2)]">
          Reading disks…
        </p>
      </StepFrame>
    );
  }

  if (usable.length === 0) {
    return (
      <StepFrame title="Bring in files from a disk" intro="Do you have files on a disk to bring in?">
        <p className="rounded-2xl bg-[var(--paper-2)] px-3.5 py-3 text-[13.5px] text-[var(--ink)]" data-testid="bring-none">
          {sources.some((s) => !s.target)
            ? 'A disk with files is here, but there is no other Files disk to copy them to. Set one up on the Disks step, or do this later from Storage.'
            : 'No disk with files on it is connected. You can copy files in later from Storage.'}
        </p>
        {error ? (
          <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
            {error}
          </p>
        ) : null}
        <StepActions onContinue={onSkip} continueLabel="Continue" />
      </StepFrame>
    );
  }

  const first = usable[0] as Source;
  return (
    <StepFrame
      title={usable.length === 1 ? `Bring in files from ${first.disk.name}` : 'Bring in files from your disks'}
      intro={`Yard copies them to ${first.target?.name ?? 'a Files disk'} while you finish. The disk you copy from is not changed.`}
    >
      {usable.map((source) => (
        <fieldset key={source.disk.id} className="m-0 flex min-w-0 flex-col border-0 p-0">
          <legend className="mb-1 text-[12.5px] font-medium text-[var(--ink-2)]">
            On {source.disk.name} ({formatBytes(source.disk.sizeBytes)}), copying to {source.target?.name}
          </legend>
          <ul className="m-0 flex list-none flex-col divide-y divide-[var(--line)] border-y border-[var(--line)] p-0">
            {source.folders.map((folder) => {
              const id = key(source.disk.id, folder.name);
              const on = id in ticked;
              return (
                <li key={id} className="flex min-h-[52px] items-center gap-3 py-2">
                  <label className="flex min-w-0 flex-1 items-center gap-3">
                    <input type="checkbox" checked={on} disabled={busy} onChange={(e) => toggle(id, e.target.checked)} />
                    <Folder className="h-[18px] w-[18px] flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate text-[14px] text-[var(--ink)]">{folder.name}</span>
                    <span className="flex-shrink-0 text-[12.5px] tabular-nums text-[var(--ink-2)]">{sizeWords(sizes[id], folder.entries)}</span>
                  </label>
                  {on ? (
                    <select
                      aria-label={`Where ${folder.name} goes`}
                      className={`${INPUT_CLASS} w-auto flex-shrink-0`}
                      value={ticked[id]}
                      disabled={busy}
                      onChange={(e) => setTicked((current) => ({ ...current, [id]: e.target.value as Destination }))}
                    >
                      {DESTINATIONS.map((d) => (
                        <option key={d.value} value={d.value}>
                          {d.label}
                        </option>
                      ))}
                    </select>
                  ) : null}
                </li>
              );
            })}
          </ul>
          {source.error ? <p className="pt-1 text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>{source.error}</p> : null}
        </fieldset>
      ))}
      <p className="text-[12.5px] text-[var(--ink-2)]">Yard counts the files first, then copies and checks every one. It keeps going after setup; Storage shows how far it is.</p>
      {problems.length > 0 ? (
        <ul role="alert" aria-label="Problems" className="m-0 flex list-none flex-col gap-1.5 p-0">
          {problems.map((p) => (
            <li key={p} className="rounded-2xl px-3 py-2.5 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
              {p}
            </li>
          ))}
        </ul>
      ) : null}
      {rsyncMissing ? (
        <InstallRsync
          onInstalled={() => {
            setRsyncMissing(false);
            setProblems([]);
          }}
        />
      ) : null}
      {error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}
      <StepActions onSkip={onSkip} onContinue={() => void copy()} continueLabel={count > 1 ? `Copy ${count} folders` : 'Copy'} disabled={count === 0} busy={busy} busyLabel="Counting files…" />
    </StepFrame>
  );
}
