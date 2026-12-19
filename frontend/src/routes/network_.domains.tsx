/**
 * @file network_.domains.tsx
 * @description The old /network/domains address: the page is now addresses, so it redirects and old links, bookmarks and notifications keep working.
 */
import { createFileRoute, redirect } from '@tanstack/react-router';

export const Route = createFileRoute('/network_/domains')({
  beforeLoad: () => {
    throw redirect({ to: '/network/addresses', replace: true });
  },
});
