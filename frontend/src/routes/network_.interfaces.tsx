/**
 * @file network_.interfaces.tsx
 * @description The old /network/interfaces address: the page is now connection, so it redirects and old links, bookmarks and notifications keep working.
 */
import { createFileRoute, redirect } from '@tanstack/react-router';

export const Route = createFileRoute('/network_/interfaces')({
  beforeLoad: () => {
    throw redirect({ to: '/network/connection', replace: true });
  },
});
