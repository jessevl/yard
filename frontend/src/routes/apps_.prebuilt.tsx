/**
 * @file apps_.prebuilt.tsx
 * @description The /apps/prebuilt route: Pre-built apps. Not nested under /apps, so it is a page of its own like New app.
 */
import { createFileRoute } from '@tanstack/react-router';
import { PrebuiltPage } from '@/features/apps/PrebuiltPage';

export const Route = createFileRoute('/apps_/prebuilt')({
  component: PrebuiltPage,
});
