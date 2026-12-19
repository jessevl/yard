/**
 * @file host_.power.tsx
 * @description The /host/power route: Power.
 */
import { createFileRoute } from '@tanstack/react-router';
import { PowerPage } from '@/features/host/PowerPage';

export const Route = createFileRoute('/host_/power')({
  component: PowerPage,
});
