/**
 * @file TopCards.tsx
 * @description The cards that sit above the yard when they apply: the box's year, the parcel after Yard updated itself and the morning after. Each renders nothing when it does not apply, in that order.
 * Used by: OverviewPage (below the header on a desktop, below the attention strip on a phone).
 */
import { MorningCard } from './MorningCard';
import { ParcelCard } from './ParcelCard';
import { YearCard } from './YearCard';

export function TopCards() {
  return (
    <>
      <YearCard />
      <ParcelCard />
      <MorningCard />
    </>
  );
}
