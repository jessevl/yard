/**
 * @file updates.tsx
 * @description The /updates route: the Apps pane's Updates page.
 */
import { createFileRoute } from '@tanstack/react-router';
import { UpdatesPage } from '@/features/apps/updates/UpdatesPage';

export const Route = createFileRoute('/updates')({
  component: UpdatesPage,
});
