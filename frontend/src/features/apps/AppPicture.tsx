/**
 * @file AppPicture.tsx
 * @description The strip under an app's header: the app's own bay on a slab of yard, a 60 px strip on a phone and, on a desktop, a small 104 by 52 px bay in the header beside the buttons so the tabs and the stats stay above the fold; the update message is the banner's alone, said once. The words stay in the page; the picture only shows them. A faded container at the bay's side means Yard keeps the old version to roll back to.
 * Used by: AppDetailPage.
 */
import { useEffect } from 'react';
import type { App } from '@/api';
import { AppBayPicture } from '@/pictures/bay';
import { useUpdatesStore } from '@/stores/updatesStore';
import { useIsMobile } from '@frameer/shell/useShellMode';

export function AppPicture({ app, compact = false }: { app: App; compact?: boolean }) {
  const mobile = useIsMobile();
  // The kept version is read from the History the store already holds; it is loaded here only when nothing has read it yet.
  const runs = useUpdatesStore((s) => s.history[app.slug]);
  useEffect(() => {
    if (app.managed && !useUpdatesStore.getState().history[app.slug]) void useUpdatesStore.getState().loadHistory(app.slug);
  }, [app.slug, app.managed]);
  const previous = Boolean(runs?.some((r) => r.canRollback));
  // Compact (desktop header): a small bay beside the buttons, so the tabs stay near the top.
  if (compact) return <AppBayPicture app={app} previous={previous} className="h-[52px] w-[104px] flex-shrink-0 overflow-hidden rounded-[var(--radius-card)]" />;
  return (
    <div className="flex items-center gap-4" data-testid="app-picture">
      <AppBayPicture app={app} previous={previous} className={`min-w-0 flex-1 overflow-hidden rounded-[var(--radius-card)] ${mobile ? 'h-[60px]' : 'h-[84px]'}`} />
    </div>
  );
}
