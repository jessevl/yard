/**
 * @file PlacementChange.tsx
 * @description The placement line of an install and its "Change": which disk the app's files go to. It offers each Files disk, or "Keep files with the databases", and writes the choice to the suite store, so the install sends it. With no other Files disk there is nothing to change and the line stands alone.
 * Used by: the Pre-built apps page (install panel) and the first-run apps step.
 */
import { useState } from 'react';
import type { Disk, Placement } from '@/api';
import { filesDisks, placementLine } from '@/lib/prebuiltText';
import { useSuiteStore } from '@/stores/suiteStore';
import { OUTLINE_BUTTON } from '@/ui/controls';

const KEEP = 'keep';

interface Props {
  /** What Yard would do now, from the list. */
  placement: Placement | undefined;
  disks: readonly Disk[];
  wizard?: boolean;
}

export function PlacementChange({ placement, disks, wizard = false }: Props) {
  const files = useSuiteStore((s) => s.files);
  const setFiles = useSuiteStore((s) => s.setFiles);
  const [open, setOpen] = useState(false);
  const choices = filesDisks(disks).filter((d) => d.serial !== placement?.state?.serial);
  const chosen = files.keepFilesWithState ? KEEP : (files.filesDisk ?? placement?.files?.serial ?? KEEP);
  // The line follows the choice, not only the default.
  let shown = placement;
  if (placement && files.keepFilesWithState) shown = { ...placement, files: null };
  else if (placement && files.filesDisk) {
    const d = choices.find((c) => c.serial === files.filesDisk);
    if (d) shown = { ...placement, files: { serial: d.serial, name: d.name } };
  }
  const line = placementLine(shown, { wizard, disks });

  if (!line) return null;
  const canChange = choices.length > 0;
  return (
    <div className="flex flex-col gap-2">
      <p className="flex flex-wrap items-center gap-2 text-[12.5px] text-[var(--ink-2)]">
        <span>{line}</span>
        {canChange ? (
          <button type="button" className="text-[var(--coral-ink)] underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
            Change
          </button>
        ) : null}
      </p>
      {open && canChange ? (
        <fieldset className="flex flex-col gap-1.5 rounded-[var(--radius-list)] border border-[var(--line)] px-3 py-2">
          <legend className="px-1 text-[12.5px] font-medium text-[var(--ink-2)]">Where the files go</legend>
          {choices.map((d) => (
            <label key={d.serial} className="flex items-center gap-2 text-[13px] text-[var(--ink)]">
              <input type="radio" name="files-disk" className="accent-[var(--coral-strong)]" checked={chosen === d.serial} onChange={() => setFiles({ filesDisk: d.serial })} />
              {d.name}
            </label>
          ))}
          <label className="flex items-center gap-2 text-[13px] text-[var(--ink)]">
            <input type="radio" name="files-disk" className="accent-[var(--coral-strong)]" checked={chosen === KEEP} onChange={() => setFiles({ keepFilesWithState: true })} />
            Keep files with the databases
          </label>
          <button type="button" className={`${OUTLINE_BUTTON} self-start`} onClick={() => setOpen(false)}>
            Done
          </button>
        </fieldset>
      ) : null}
    </div>
  );
}
