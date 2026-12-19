/**
 * @file storage_.shares.tsx
 * @description The /storage/shares route: SMB shares. Not nested under /storage, so Storage's own page stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { SharesPage } from '@/features/shares/SharesPage';

export const Route = createFileRoute('/storage_/shares')({
  component: SharesPage,
});
