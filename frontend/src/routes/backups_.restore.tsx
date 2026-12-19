/**
 * @file backups_.restore.tsx
 * @description The /backups/restore route: Restore, a page of the Backups pane. Not nested under /backups, so Backups stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { RestorePage } from '@/features/backups/RestorePage';

export const Route = createFileRoute('/backups_/restore')({
  component: RestorePage,
});
