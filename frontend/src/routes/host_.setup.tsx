/**
 * @file host_.setup.tsx
 * @description The /host/setup route: the first-run wizard's progress and the way to open it again.
 */
import { createFileRoute } from '@tanstack/react-router';
import { HostSetupPage } from '@/features/firstrun/HostSetupPage';

export const Route = createFileRoute('/host_/setup')({
  component: HostSetupPage,
});
