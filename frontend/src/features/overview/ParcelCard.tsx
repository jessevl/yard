/**
 * @file ParcelCard.tsx
 * @description "What's new" as a parcel on the step: after Yard has updated itself, a card says which version arrived. "Open" shows up to three lines from that release's notes (or that the version is installed, with a link to Updates); "Done" puts the parcel away for that version. It reads Yard's own status, which Overview does not otherwise load.
 * Used by: TopCards.
 */
import { useEffect, useState } from 'react';
import { AppLink } from '@frameer/shell/AppLink';
import { PARCEL_KEY, parcelDue, parcelLines, readStored, writeStored } from '@/pictures/moments/model';
import { ParcelPicture } from '@/pictures/moments';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { useIsMobile } from '@frameer/shell/useShellMode';

export function ParcelCard() {
  const status = useYardUpdateStore((s) => s.status);
  const mobile = useIsMobile();
  const [opened, setOpened] = useState(false);
  const [done, setDone] = useState<string | null>(() => readStored(PARCEL_KEY));
  useEffect(() => {
    void useYardUpdateStore.getState().load();
  }, []);

  if (!status || !parcelDue(status, done)) return null;
  const lines = opened ? parcelLines(status) : [];
  const finish = () => {
    writeStored(PARCEL_KEY, status.version);
    setDone(status.version);
  };

  return (
    <section aria-label="What's new" className="flex min-w-0 items-center gap-4 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
      <ParcelPicture opened={opened} className={mobile ? 'h-[90px] w-[120px] flex-shrink-0' : 'h-[120px] w-[160px] flex-shrink-0'} />
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <h2 className="text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">Yard {status.version} has arrived</h2>
        {!opened ? (
          <p className="text-[13px] text-[var(--ink-2)]">Yard updated itself. A parcel is waiting on the step.</p>
        ) : lines.length > 0 ? (
          <ul className="flex list-disc flex-col gap-1 pl-4 text-[13px] text-[var(--ink)]">
            {lines.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ul>
        ) : (
          <p className="text-[13px] text-[var(--ink)]">
            Yard {status.version} is installed.{' '}
            <AppLink href="/host" className="font-medium text-[var(--coral-ink)] hover:underline">
              See Updates
            </AppLink>
          </p>
        )}
        <div className="flex gap-2">
          {opened ? (
            <button type="button" className={OUTLINE_BUTTON} onClick={finish}>
              Done
            </button>
          ) : (
            <button type="button" className={CORAL_BUTTON} onClick={() => setOpened(true)}>
              Open
            </button>
          )}
        </div>
      </div>
    </section>
  );
}
