/**
 * @file host_.scheduled.tsx
 * @description The /host/scheduled route: Scheduled tasks.
 */
import { createFileRoute } from '@tanstack/react-router';
import { ScheduledPage } from '@/features/host/ScheduledPage';

export const Route = createFileRoute('/host_/scheduled')({
  component: ScheduledPage,
});
