/**
 * @file host_.yard.tsx
 * @description The old /host/yard address: Yard's own update is now a tile on Updates, so it redirects and old links, bookmarks and notifications keep working.
 */
import { createFileRoute, redirect } from '@tanstack/react-router';

export const Route = createFileRoute('/host_/yard')({
  beforeLoad: () => {
    throw redirect({ to: '/host', replace: true });
  },
});
