/**
 * @file FolderChooser.tsx
 * @description Where restored files go, chosen by looking, not typing: Yard's own folders grouped by disk (the folders and shares of the storage map, the same list the folder picker of an app's settings uses), a tap goes into a folder and shows its subfolders (the browse endpoint of the moves), and the files go into a new folder inside the one you are in, named like "Restored 8 Dec 2026" (editable; empty means straight into it). "Somewhere else…" takes a typed path for a place Yard has no folder for, such as a folder on a USB disk. It reports the full target path, or '' while nothing is chosen.
 * Used by: the restore panel (NamesActions and RestoreActions).
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { browseDisk, requestErrorMessage } from '@/api';
import { Check, ChevronLeft, ChevronRight, Folder, Share2 } from '@/icons/chrome';
import { useStorageMap } from '@/lib/useStorageMap';
import { useDisksStore } from '@/stores/disksStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { MapDiskJar } from '@/ui/moves/diskParts';
import { cleanFolderName, defaultRestoreName, relOnMount, targetOf } from './chooserModel';
import { groupsOf } from './pickerModel';

/** Where the person is: one of Yard's folders (`top`, by name) or a folder inside it. */
interface Place {
  serial: string;
  top: string;
  topAbs: string;
  abs: string;
}

const ROW = 'flex min-h-[40px] w-full min-w-0 items-center gap-2.5 rounded-[11px] px-2.5 text-left text-[13.5px] text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';
const LINK = 'self-start rounded-sm text-[13px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

export function FolderChooser({ onChange }: { onChange: (target: string) => void }) {
  const { map } = useStorageMap();
  const disks = useDisksStore((s) => s.list?.disks);
  const [place, setPlace] = useState<Place | null>(null);
  const [subs, setSubs] = useState<string[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [name, setName] = useState(() => defaultRestoreName());
  const [elsewhere, setElsewhere] = useState(false);
  const [typed, setTyped] = useState('');
  const asked = useRef(0);

  useEffect(() => {
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, []);

  const groups = useMemo(() => groupsOf(map, null).filter((g) => g.options.length > 0), [map]);

  const base = elsewhere ? (typed.trim().startsWith('/') ? typed.trim() : '') : (place?.abs ?? '');
  const target = targetOf(base, name);
  useEffect(() => onChange(target), [target, onChange]);

  const enter = (next: Place) => {
    setPlace(next);
    setSubs(null);
    setProblem(null);
    const mount = disks?.find((d) => d.serial === next.serial)?.mount ?? '';
    const rel = mount ? relOnMount(next.abs, mount) : null;
    if (rel === null) {
      setSubs([]);
      return;
    }
    const ticket = ++asked.current;
    browseDisk(next.serial, rel).then(
      (l) => {
        if (asked.current === ticket) setSubs(l.folders.map((f) => f.name));
      },
      (reason: unknown) => {
        if (asked.current !== ticket) return;
        setSubs([]);
        setProblem(requestErrorMessage(reason, 'Yard could not read the folders in here.'));
      },
    );
  };
  const up = () => {
    if (!place) return;
    if (place.abs === place.topAbs) {
      setPlace(null);
      setSubs(null);
      return;
    }
    enter({ ...place, abs: place.abs.slice(0, place.abs.lastIndexOf('/')) });
  };
  const crumb = place ? [place.top, ...place.abs.slice(place.topAbs.length).split('/').filter(Boolean)].join(' › ') : '';

  return (
    <div className="flex flex-col gap-3" data-testid="folder-chooser">
      {elsewhere ? (
        <TextField
          label="Folder on the box"
          placeholder="/media/usb-disk/restore"
          value={typed}
          onChange={(e) => setTyped(e.target.value)}
          spellCheck={false}
          autoComplete="off"
          help="The whole path, for example a folder on a USB disk. Yard makes it if it is not there."
          data-autofocus
        />
      ) : (
        <div className="flex flex-col gap-1.5">
          <div className="flex min-h-9 items-center gap-2">
            {place ? (
              <button type="button" className={OUTLINE_BUTTON} onClick={up} aria-label="Up one folder">
                <ChevronLeft className="h-4 w-4" aria-hidden="true" />
              </button>
            ) : null}
            <p className="min-w-0 flex-1 truncate text-[12.5px] font-medium text-[var(--ink-2)]" title={place?.abs} data-testid="chooser-place">
              {place ? crumb : 'Choose one of Yard’s folders'}
            </p>
          </div>
          <div role="group" aria-label={place ? `Folders in ${crumb}` : 'Yard’s folders'} className="flex max-h-[260px] flex-col gap-0.5 overflow-y-auto rounded-2xl border border-[var(--line)] bg-[var(--paper)] p-1.5">
            {place ? (
              <>
                {subs === null ? <p className="px-2.5 py-2 text-[13px] text-[var(--ink-2)]">Reading the folders…</p> : null}
                {subs?.length === 0 && !problem ? <p className="px-2.5 py-2 text-[13px] text-[var(--ink-2)]">No folders in here. The files go in here.</p> : null}
                {problem ? <p role="alert" className="px-2.5 py-2 text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>{problem}</p> : null}
                {subs?.map((s) => (
                  <button key={s} type="button" className={ROW} onClick={() => enter({ ...place, abs: `${place.abs}/${s}` })}>
                    <Folder className="h-[18px] w-[18px] flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate">{s}</span>
                    <ChevronRight className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                  </button>
                ))}
              </>
            ) : (
              <>
                {map === null ? <p className="px-2.5 py-2 text-[13px] text-[var(--ink-2)]">Reading your folders…</p> : null}
                {map && groups.length === 0 ? <p className="px-2.5 py-2 text-[13px] text-[var(--ink-2)]">Yard has no folders yet. Make one in Storage, or choose Somewhere else.</p> : null}
                {groups.map((g) => (
                  <div key={g.disk.serial} role="group" aria-label={g.disk.name} className="flex flex-col gap-0.5">
                    <div className="flex items-center gap-2 px-2.5 pb-0.5 pt-2 text-[12px] font-semibold text-[var(--ink-2)]">
                      <MapDiskJar disk={g.disk} size={16} />
                      {g.disk.name}
                    </div>
                    {g.options.map((o) => {
                      const Icon = o.shared ? Share2 : Folder;
                      return (
                        <button key={o.value} type="button" className={ROW} aria-label={o.note ? `${o.name}, ${o.note}` : o.name} onClick={() => enter({ serial: g.disk.serial, top: o.name, topAbs: o.value, abs: o.value })}>
                          <Icon className="h-[18px] w-[18px] flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                          <span className="min-w-0 flex-1 truncate">{o.name}</span>
                          {o.note ? <span className="flex-shrink-0 text-xs text-[var(--ink-2)]">{o.note}</span> : null}
                          <ChevronRight className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                        </button>
                      );
                    })}
                  </div>
                ))}
              </>
            )}
          </div>
        </div>
      )}
      {base ? (
        <TextField
          label="New folder for the files"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onBlur={() => setName((n) => cleanFolderName(n))}
          autoComplete="off"
          spellCheck={false}
          help={name.trim() ? 'Yard makes it inside the folder you picked.' : 'Empty: the files go straight into the folder you picked.'}
        />
      ) : null}
      {target ? (
        <p className="flex min-w-0 items-start gap-2 rounded-2xl bg-[var(--coral-soft)] px-3 py-2 text-[12.5px] text-[var(--ink)]" data-testid="chooser-target">
          <Check className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            The files go into <span className="font-mono text-[12px]">{target}</span>
          </span>
        </p>
      ) : null}
      <button type="button" className={LINK} onClick={() => setElsewhere(!elsewhere)}>
        {elsewhere ? 'Pick one of Yard’s folders' : 'Somewhere else…'}
      </button>
    </div>
  );
}
