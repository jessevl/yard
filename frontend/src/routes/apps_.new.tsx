/**
 * @file apps_.new.tsx
 * @description The /apps/new route: New app. `?mode=container` opens the single-container form and `?mode=compose` the compose file; without one the page opens the form for a first app and otherwise the way the person used last. Not nested under /apps, so it is a page of its own like the app detail.
 */
import { createFileRoute } from '@tanstack/react-router';
import { NewAppPage } from '@/features/apps/compose/NewAppPage';
import { rememberedMode } from '@/features/apps/compose/newAppMode';

export const Route = createFileRoute('/apps_/new')({
  validateSearch: (search: Record<string, unknown>): { mode?: 'compose' | 'container' } => (search.mode === 'container' || search.mode === 'compose' ? { mode: search.mode } : {}),
  component: function NewAppRoute() {
    const search = Route.useSearch();
    const mode = search.mode ?? rememberedMode();
    return <NewAppPage key={mode} initialMode={mode} />;
  },
});
