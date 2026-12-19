/**
 * @file activity.tsx
 * @description The /activity route: the full activity feed.
 */
import { createFileRoute } from '@tanstack/react-router';
import { ActivityPage } from '@/features/activity/ActivityPage';

export const Route = createFileRoute('/activity')({
  component: ActivityPage,
});
