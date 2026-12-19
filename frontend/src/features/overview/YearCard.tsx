/**
 * @file YearCard.tsx
 * @description The box's year: from 24 December to 1 January, until closed, a card with four clay plinths (days up, updates, backups, apps) and the numbers in words under them. `?year=1` shows it at any time. The counts come from the year endpoint, read when the card is due; a failed read leaves the card out.
 * Used by: TopCards.
 */
import { useEffect, useState } from 'react';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { readStored, writeStored } from '@/pictures/moments/model';
import { YearPicture } from '@/pictures/year';
import { YEAR_KEY, yearLines, yearModel, yearToShow } from '@/pictures/year/model';
import { useYearStore } from '@/stores/yearStore';
import { Card, CardHeader } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';

export function YearCard() {
  const mobile = useIsMobile();
  const [closed, setClosed] = useState<string | null>(() => readStored(YEAR_KEY));
  const due = yearToShow(new Date(), window.location.search, closed);
  const data = useYearStore((s) => s.year);
  useEffect(() => {
    if (due !== null) void useYearStore.getState().load(due);
  }, [due]);

  if (due === null || !data || data.year !== due) return null;
  const lines = yearLines(data);
  return (
    <Card label={`Your box in ${due}`}>
      <div className="flex items-center gap-2.5">
        <div className="min-w-0 flex-1">
          <CardHeader title={`Your box in ${due}`} />
        </div>
        <button
          type="button"
          className={OUTLINE_BUTTON}
          onClick={() => {
            writeStored(YEAR_KEY, String(due));
            setClosed(String(due));
          }}
        >
          Close
        </button>
      </div>
      <YearPicture model={yearModel(data)} className={`w-full ${mobile ? 'h-[180px]' : 'h-[220px]'}`} />
      <ul className="grid grid-cols-4 gap-2 text-center text-[12.5px] leading-snug text-[var(--ink-2)]" aria-label="The year in numbers">
        {lines.map((line) => (
          <li key={line}>{line}</li>
        ))}
      </ul>
    </Card>
  );
}
