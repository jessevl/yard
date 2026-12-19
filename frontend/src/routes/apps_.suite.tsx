/**
 * @file apps_.suite.tsx
 * @description /apps/suite redirects to /apps/prebuilt, the page that lists the suite apps, so bookmarks and links to it work.
 */
import { createFileRoute, redirect } from '@tanstack/react-router';

export const Route = createFileRoute('/apps_/suite')({
  beforeLoad: () => {
    throw redirect({ to: '/apps/prebuilt', replace: true });
  },
});
