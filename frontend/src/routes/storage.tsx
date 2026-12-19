/**
 * @file storage.tsx
 * @description The /storage route: Disks.
 */
import { createFileRoute } from '@tanstack/react-router';
import { DisksPage } from '@/features/storage/DisksPage';

export const Route = createFileRoute('/storage')({
  component: DisksPage,
});
