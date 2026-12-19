/**
 * @file MorningCard.tsx
 * @description "The morning after": on the first Overview visit of a day, between 05:00 and 14:00, when something was logged overnight (22:00 to 07:00), a card shows the yard in morning light and up to five of those entries with their time, title and level. It is marked seen the first time it shows, so the next visit does not repeat it; "Got it" puts it away at once. Reads the activity feed Overview already loads.
 * Used by: TopCards.
 */
import { useEffect, useState } from 'react';
import { AppLink } from '@frameer/shell/AppLink';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { useNow } from '@/lib/useNow';
import { clockOf, localDate, MORNING_KEY, morningDue, morningLines } from '@/pictures/morning/model';
import { MorningPicture } from '@/pictures/morning';
import { readStored, writeStored } from '@/pictures/moments/model';
import { useYardModel } from '@/pictures/yard/useYardModel';
import { useActivityStore } from '@/stores/activityStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { StatusChip } from '@/ui/StatusChip';
import { activityStatus } from '@/ui/status';

export function MorningCard() {
  const items = useActivityStore((s) => s.items);
  const model = useYardModel();
  const mobile = useIsMobile();
  const now = new Date(useNow());
  // What was stored when the page opened: the card stays for this visit even after it has marked itself seen.
  const [seenBefore] = useState<string | null>(() => readStored(MORNING_KEY));
  const [gotIt, setGotIt] = useState(false);
  const night = morningLines(items, now);
  const due = !gotIt && morningDue(now, night, seenBefore);
  const today = localDate(now);
  useEffect(() => {
    if (due) writeStored(MORNING_KEY, today);
  }, [due, today]);

  if (!due) return null;
  return (
    <section aria-label="The morning after" className="flex min-w-0 items-center gap-4 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
      <MorningPicture model={model} className={mobile ? 'h-[90px] w-[120px] flex-shrink-0' : 'h-[120px] w-[160px] flex-shrink-0'} />
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <h2 className="text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">While you slept</h2>
        <ul className="flex flex-col gap-1.5">
          {night.lines.map((entry) => (
            <li key={entry.id} className="flex min-w-0 items-center gap-2 text-[13px] text-[var(--ink)]">
              <span className="w-[42px] flex-shrink-0 tabular-nums text-[var(--ink-2)]">{clockOf(entry)}</span>
              <span className="min-w-0 flex-1 truncate">{entry.title}</span>
              <StatusChip status={activityStatus(entry.level)} />
            </li>
          ))}
        </ul>
        <div className="flex flex-wrap items-center gap-3">
          {night.more > 0 ? (
            <AppLink href="/activity" className="text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline">
              and {night.more} more
            </AppLink>
          ) : null}
          <button type="button" className={OUTLINE_BUTTON} onClick={() => setGotIt(true)}>
            Got it
          </button>
        </div>
      </div>
    </section>
  );
}
