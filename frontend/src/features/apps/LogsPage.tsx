/**
 * @file LogsPage.tsx
 * @description The Apps pane's Logs page: pick an app (and then a service) to read and follow its log, the same view as App detail's Logs tab.
 * Used by: the /logs route.
 */
import { useEffect, useState } from 'react';
import { useAppsStore } from '@/stores/appsStore';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { LogsView } from './LogsView';

export function LogsPage() {
  const list = useAppsStore((s) => s.list);
  const error = useAppsStore((s) => s.listError);
  const [slug, setSlug] = useState(() => new URLSearchParams(window.location.search).get('app') ?? '');
  useEffect(() => {
    void useAppsStore.getState().loadList();
  }, []);
  const apps = list?.apps ?? [];
  const app = apps.find((a) => a.slug === slug) ?? apps[0];

  return (
    <Page testId="logs-page">
      <PageHeader
        title="Logs"
        sub="Read and follow an app’s log, one service or all of them."
        actions={
          <label className="flex items-center gap-2 text-[13px] text-[var(--ink-2)]">
            App
            <select
              value={app?.slug ?? ''}
              onChange={(event) => setSlug(event.target.value)}
              className="h-8 rounded-full border border-[var(--line-2)] bg-[var(--paper)] px-3 text-[13px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
            >
              {apps.map((a) => (
                <option key={a.slug} value={a.slug}>
                  {a.name}
                  {a.managed ? '' : ' (not started by Yard)'}
                </option>
              ))}
            </select>
          </label>
        }
      />
      <ErrorLine message={error} />
      {app ? (
        <LogsView key={app.slug} app={app} />
      ) : (
        <EmptyState kind="search" size="compact">
          {list ? 'Docker runs no apps on this server.' : 'Reading the apps from Docker…'}
        </EmptyState>
      )}
    </Page>
  );
}
