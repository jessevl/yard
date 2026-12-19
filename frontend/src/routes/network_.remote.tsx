/**
 * @file network_.remote.tsx
 * @description The old /network/remote address: the page is now away, so it redirects and old links, bookmarks and notifications keep working.
 */
import { createFileRoute, redirect } from '@tanstack/react-router';

export const Route = createFileRoute('/network_/remote')({
  beforeLoad: () => {
    throw redirect({ to: '/network/away', replace: true });
  },
});
