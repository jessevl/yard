/**
 * @file host.tsx
 * @description The /host route: the Host section's landing page, Host updates.
 */
import { createFileRoute } from '@tanstack/react-router';
import { HostUpdatesPage } from '@/features/host/HostUpdatesPage';

export const Route = createFileRoute('/host')({
  component: HostUpdatesPage,
});
