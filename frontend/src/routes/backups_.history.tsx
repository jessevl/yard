/**
 * @file backups_.history.tsx
 * @description The /backups/history route: History, a page of the Backups pane. Not nested under /backups, so Backups stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { HistoryPage } from '@/features/backups/HistoryPage';

export const Route = createFileRoute('/backups_/history')({
  component: HistoryPage,
});
