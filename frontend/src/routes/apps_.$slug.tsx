/**
 * @file apps_.$slug.tsx
 * @description The /apps/$slug route: App detail. Not nested under /apps, so the list and the detail are pages of their own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { AppDetailPage } from '@/features/apps/AppDetailPage';

export const Route = createFileRoute('/apps_/$slug')({
  component: function AppDetailRoute() {
    const { slug } = Route.useParams();
    // A new slug is a new page: its tab and stream start fresh.
    return <AppDetailPage key={slug} slug={slug} />;
  },
});
