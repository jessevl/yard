/**
 * @file logs.tsx
 * @description The /logs route: the Apps pane's Logs page.
 */
import { createFileRoute } from '@tanstack/react-router';
import { LogsPage } from '@/features/apps/LogsPage';

export const Route = createFileRoute('/logs')({
  component: LogsPage,
});
