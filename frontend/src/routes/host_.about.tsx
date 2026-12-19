/**
 * @file host_.about.tsx
 * @description The /host/about route: About.
 */
import { createFileRoute } from '@tanstack/react-router';
import { AboutPage } from '@/features/host/AboutPage';

export const Route = createFileRoute('/host_/about')({
  component: AboutPage,
});
