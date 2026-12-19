/**
 * @file backups_.destinations.tsx
 * @description The /backups/destinations route: Destinations, a page of the Backups pane. Not nested under /backups, so Backups stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { DestinationsPage } from '@/features/backups/DestinationsPage';

export const Route = createFileRoute('/backups_/destinations')({
  component: DestinationsPage,
});
