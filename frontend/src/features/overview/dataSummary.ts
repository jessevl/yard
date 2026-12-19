/**
 * @file dataSummary.ts
 * @description The sentence under the Overview's disks about what is backed up, built so it never disagrees with the Backups page.
 * Used by: OverviewCards.
 */
import { uncoveredItems, uncoveredSentence } from '@/lib/backupText';

/**
 * Worst news first: a failing or stale backup is the map's sentence; otherwise what no backup covers is said from the
 * same list as the Backups page, so the Overview, Storage and Backups never give different counts.
 */
export function dataSummary(summary: { sentence: string; worst: string }, items: Parameters<typeof uncoveredItems>[0] | undefined): { sentence: string; worst: string } {
  if (!items || summary.worst === 'failing' || summary.worst === 'stale') return summary;
  return uncoveredItems(items).length > 0 ? { sentence: uncoveredSentence(items), worst: 'uncovered' } : summary;
}
