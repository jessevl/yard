/**
 * @file host_.appearance.tsx
 * @description The /host/appearance route: Appearance.
 */
import { createFileRoute } from '@tanstack/react-router';
import { AppearancePage } from '@/features/host/AppearancePage';

export const Route = createFileRoute('/host_/appearance')({
  component: AppearancePage,
});
