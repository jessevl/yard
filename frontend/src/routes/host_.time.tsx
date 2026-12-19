/**
 * @file host_.time.tsx
 * @description The /host/time route: Time and language.
 */
import { createFileRoute } from '@tanstack/react-router';
import { TimePage } from '@/features/host/TimePage';

export const Route = createFileRoute('/host_/time')({
  component: TimePage,
});
