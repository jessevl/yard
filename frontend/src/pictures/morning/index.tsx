/**
 * @file index.tsx
 * @description The yard in morning light for the "morning after" card: the same yard as Overview's, drawn as at 08:00 (the sun is low and from the east), small and decorative because the card's lines carry the words. The canvas loads lazily through the yard's own picture.
 * Used by: features/overview/MorningCard.tsx.
 */
import { YardPicture } from '@/pictures/yard';
import type { YardModel } from '@/pictures/yard/model';

/** The hour the card shows the yard at. */
export const MORNING_HOUR = 8;

export function MorningPicture({ model, className }: { model: YardModel; className?: string }) {
  return <YardPicture model={model} hour={MORNING_HOUR} decorative className={className} />;
}
