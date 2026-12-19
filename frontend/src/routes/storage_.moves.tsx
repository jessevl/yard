/**
 * @file storage_.moves.tsx
 * @description The /storage/moves route: running and past moves between disks. Not nested under /storage, so Disks stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { MovesPage } from '@/features/storage/MovesPage';

export const Route = createFileRoute('/storage_/moves')({
  component: MovesPage,
});
