/**
 * @file storage_.usage.tsx
 * @description The old /storage/usage address: Usage folded into the Disks page, so it redirects to /storage and bookmarks and links keep working.
 */
import { createFileRoute, redirect } from '@tanstack/react-router';

export const Route = createFileRoute('/storage_/usage')({
  beforeLoad: () => {
    throw redirect({ to: '/storage', replace: true });
  },
});
