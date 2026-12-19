/**
 * @file storage_.folders.tsx
 * @description The /storage/folders route: folders on disks. Not nested under /storage, so Disks stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { FoldersPage } from '@/features/storage/FoldersPage';

export const Route = createFileRoute('/storage_/folders')({
  component: FoldersPage,
});
