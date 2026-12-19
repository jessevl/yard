/**
 * @file host_.logs.tsx
 * @description The /host/logs route: the server journal.
 */
import { createFileRoute } from '@tanstack/react-router';
import { HostLogsPage } from '@/features/host/HostLogsPage';

export const Route = createFileRoute('/host_/logs')({
  component: HostLogsPage,
});
