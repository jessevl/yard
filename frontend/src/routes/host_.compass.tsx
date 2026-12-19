/**
 * @file host_.compass.tsx
 * @description The /host/compass route: Compass, the local AI companion for the apps.
 */
import { createFileRoute } from '@tanstack/react-router';
import { CompassPage } from '@/features/host/CompassPage';

export const Route = createFileRoute('/host_/compass')({
  component: CompassPage,
});
