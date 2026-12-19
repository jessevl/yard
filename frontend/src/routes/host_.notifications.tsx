/**
 * @file host_.notifications.tsx
 * @description The /host/notifications route: where alerts are sent. Not nested under /host, so Host's own page stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { NotificationSettingsPage } from '@/features/notifications/NotificationSettingsPage';

export const Route = createFileRoute('/host_/notifications')({
  component: NotificationSettingsPage,
});
