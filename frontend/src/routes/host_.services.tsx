/**
 * @file host_.services.tsx
 * @description The /host/services route: Services.
 */
import { createFileRoute } from '@tanstack/react-router';
import { ServicesPage } from '@/features/host/ServicesPage';

export const Route = createFileRoute('/host_/services')({
  component: ServicesPage,
});
