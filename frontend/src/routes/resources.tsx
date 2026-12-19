/**
 * @file resources.tsx
 * @description The /resources route: Resources.
 */
import { createFileRoute } from '@tanstack/react-router';
import { ResourcesPage } from '@/features/resources/ResourcesPage';

export const Route = createFileRoute('/resources')({
  component: ResourcesPage,
});
