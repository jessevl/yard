/**
 * @file AppsPage.tsx
 * @description Apps: the header with the totals, "Check for updates" and the "New app" button (a compose file or a single container), four summary tiles (running, memory, storage, updates), the filter tabs with their counts, a search box, the List / Tiles switch (remembered on this browser), the apps themselves with a "…" menu on each (open, start or restart and stop, recreate, shell, logs, remove) and the banner about containers Yard didn't start. On a phone the apps are one column of rows. Shell and Remove open their dialogs here. It follows `metrics/apps` and each app's topic while open.
 * Used by: the /apps route.
 */
import { isTouch } from '@/lib/touch';
import { useEffect, useState } from 'react';
import type { App, ContainerSample } from '@/api';
import { Search } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useAppTopics } from '@/lib/useAppTopics';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { useTopic } from '@/lib/useTopic';
import { useAppsStore } from '@/stores/appsStore';
import { useHostStore } from '@/stores/hostStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { useStorageMap } from '@/lib/useStorageMap';
import { OUTLINE_BUTTON, Segmented, Tabs } from '@/ui/controls';
import { AppLink } from '@frameer/shell/AppLink';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';
import { useSettled } from '@/ui/useSettled';
import { BulkBar } from './BulkBar';
import { SORT_CHOICES, sortApps, storedSort, storeSort, type Sort, type SortKey } from './appSort';
import { useAppSelection } from './useAppSelection';
import { filterApps, FILTERS, ignoredApps, rollup, searchApps, unmanagedApps, type AppFilter } from './appFilters';
import { AppRowMenu } from './AppRowMenu';
import { NewAppMenu } from './appParts';
import { AppsColumn, AppsTable, AppsTiles } from './AppsViews';
import { AppsSummary } from './AppsSummary';
import { RemoveAppDialog } from './RemoveAppDialog';
import { ShellDialog } from './terminal/ShellDialog';
import { UnmanagedBanner } from './UnmanagedBanner';
import { EmptyScene } from '@/pictures/empty';

type View = 'table' | 'tiles';
const VIEW_KEY = 'yard.apps.view';

function storedView(): View {
  try {
    return window.localStorage.getItem(VIEW_KEY) === 'tiles' ? 'tiles' : 'table';
  } catch {
    return 'table';
  }
}

type Dialog = { kind: 'shell' | 'remove'; app: App } | null;

export function AppsPage() {
  const mobile = useIsMobile();
  const list = useAppsStore((s) => s.list);
  const error = useAppsStore((s) => s.listError);
  const [filter, setFilter] = useState<AppFilter>('all');
  const [query, setQuery] = useState('');
  const [updatesOnly, setUpdatesOnly] = useState(false);
  const [sort, setSort] = useState<Sort>(storedSort);
  const [view, setView] = useState<View>(storedView);
  const [dialog, setDialog] = useState<Dialog>(null);
  useEffect(() => {
    void useAppsStore.getState().loadList();
    void useUpdatesStore.getState().loadRoutes();
    void useUpdatesStore.getState().loadAll();
    if (!useHostStore.getState().summary) void useHostStore.getState().load();
  }, []);
  const { map } = useStorageMap();
  const memTotal = useHostStore((s) => s.summary?.memTotal ?? 0);
  const states = useUpdatesStore((s) => s.states);
  useTopic<ContainerSample[]>('metrics/apps', (samples) => useAppsStore.getState().applySamples(samples));
  const settled = useSettled(Boolean(list || error));
  const apps = list?.apps ?? [];
  useAppTopics(apps.map((app) => app.slug));

  const checking = useUpdatesStore((s) => Boolean(s.checking['*']));
  const checkError = useUpdatesStore((s) => s.checkError['*']);
  const counts = rollup(apps);
  const shown = sortApps(searchApps(filterApps(apps, filter), query).filter((a) => !updatesOnly || a.updateAvailable), sort);
  const selection = useAppSelection(shown.map((a) => a.slug));
  const ticked = shown.filter((a) => selection.selected.has(a.slug));
  const totals = list?.totals;
  const sub = list && totals ? `${counts.all} ${counts.all === 1 ? 'app' : 'apps'} · ${totals.containers} containers · using ${formatBytes(totals.memBytes)} memory` : 'Reading the apps from Docker…';

  const chooseSort = (next: Sort) => {
    setSort(next);
    storeSort(next);
  };
  const chooseView = (next: View) => {
    setView(next);
    try {
      window.localStorage.setItem(VIEW_KEY, next);
    } catch {
      // Private mode: the choice lasts until the page closes.
    }
  };
  const menu = (app: App) => <AppRowMenu app={app} onShell={() => setDialog({ kind: 'shell', app })} onRemove={() => setDialog({ kind: 'remove', app })} />;

  return (
    <Page testId="apps-page">
      <PageHeader
        title="Apps"
        sub={sub}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <button type="button" className={OUTLINE_BUTTON} disabled={checking} onClick={() => void useUpdatesStore.getState().check()}>
              {checking ? 'Checking…' : 'Check for updates'}
            </button>
            <AppLink href="/apps/prebuilt" className={OUTLINE_BUTTON}>
              Pre-built apps
            </AppLink>
            <NewAppMenu />
          </div>
        }
      />
      <ErrorLine message={error ?? checkError ?? null} />
      {settled ? (
        <>
        {list && !mobile ? <AppsSummary apps={apps.filter((a) => a.managed)} memUsed={totals?.memBytes ?? 0} memTotal={memTotal} map={map} states={states} updates={counts.updates} /> : null}
        <div className={`flex flex-col ${mobile ? 'gap-3' : 'gap-5'}`}>
        {ticked.length > 0 && !mobile ? (
          // On desktop the bar takes the toolbar's place and overlays it, so the table never moves; a zero-height sticky anchor keeps it on screen while the list scrolls under it.
          <div className="sticky top-0 z-20 -mb-5 h-0">
            <div className="absolute inset-x-0 top-0 rounded-[var(--radius-list)] bg-[var(--paper)]">
              <BulkBar apps={ticked} onClear={selection.clear} />
            </div>
          </div>
        ) : null}
        <div className={`flex flex-wrap items-center gap-x-3 gap-y-2 ${ticked.length > 0 && !mobile ? 'invisible' : ''}`}>
          <div className="min-w-0 flex-1 overflow-x-auto max-md:[mask-image:linear-gradient(to_right,#000_calc(100%-28px),transparent)] max-md:[&>[role=tablist]]:pr-8">
            <Tabs idPrefix="apps" label="Filter apps" current={filter} onChange={setFilter} tabs={FILTERS.map((f) => ({ ...f, count: counts[f.id] }))} />
          </div>
          <div className="flex items-center gap-2 max-md:w-full max-md:flex-wrap">
            <label className="relative flex items-center max-md:w-full">
              <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-[var(--ink-2)]" aria-hidden="true" />
              <input
                type="search"
                aria-label="Search apps"
                placeholder={isTouch() ? 'Search apps' : 'Search apps  /'}
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Escape') {
                    setQuery('');
                    event.currentTarget.blur();
                  }
                }}
                className="h-8 w-44 rounded-full border border-[var(--line-2)] bg-[var(--paper)] pl-8 pr-3 text-[13px] text-[var(--ink)] placeholder:text-[var(--ink-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] max-md:w-full"
              />
            </label>
            <button type="button" aria-pressed={updatesOnly} onClick={() => setUpdatesOnly((v) => !v)} className={`${OUTLINE_BUTTON} aria-pressed:border-[var(--coral-line)] aria-pressed:bg-[var(--coral-soft)]`} title="Only apps with a newer image; combines with the tabs and the search">
              Has update
            </button>
            {mobile || view === 'tiles' ? (
              <select
                aria-label="Sort apps"
                value={`${sort.key}:${sort.dir}`}
                onChange={(event) => {
                  const [key, dir] = event.target.value.split(':');
                  chooseSort({ key: key as SortKey, dir: dir === 'desc' ? 'desc' : 'asc' });
                }}
                className="h-8 min-w-0 max-w-full rounded-full border border-[var(--line-2)] bg-[var(--paper)] px-2.5 text-[13px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
              >
                {SORT_CHOICES.map((c) => (
                  <option key={`${c.key}:${c.dir}`} value={`${c.key}:${c.dir}`}>
                    {c.label}
                  </option>
                ))}
              </select>
            ) : null}
            {mobile ? null : (
              <Segmented
                label="View"
                value={view}
                onChange={chooseView}
                options={[
                  { value: 'table', label: 'List' },
                  { value: 'tiles', label: 'Tiles' },
                ]}
              />
            )}
          </div>
        </div>
        {ticked.length > 0 && mobile ? <BulkBar apps={ticked} onClear={selection.clear} sheet /> : null}
        <div id="apps-panel" role="tabpanel" aria-labelledby={`apps-tab-${filter}`} className="flex flex-col gap-5">
          {shown.length === 0 ? (
            <EmptyScene scene={list && !query && filter === 'all' && !updatesOnly ? 'apps' : null}>
              <EmptyState kind={filter === 'attention' && !query ? 'clear' : 'search'} size="compact" title={list ? undefined : 'Reading the apps…'}>
                {!list
                  ? 'Yard is asking Docker.'
                  : query
                    ? `No app matches “${query}”.`
                    : filter === 'updates'
                      ? 'Every app is up to date as of the last check. Check for updates asks the registries now.'
                      : filter === 'attention'
                        ? 'Every app is running as it should.'
                        : filter === 'all'
                          ? 'Docker runs no apps Yard manages yet. Use New app to deploy one from a compose file.'
                          : 'No app is in this state.'}
              </EmptyState>
            </EmptyScene>
          ) : mobile ? (
            <AppsColumn apps={shown} menu={menu} selection={selection} />
          ) : view === 'tiles' ? (
            <AppsTiles apps={shown} menu={menu} map={map} />
          ) : (
            <AppsTable apps={shown} menu={menu} map={map} sort={sort} onSort={chooseSort} selection={selection} />
          )}
          <UnmanagedBanner apps={unmanagedApps(apps)} ignored={ignoredApps(apps)} />
        </div>
        </div>
        </>
      ) : (
        <PageSkeleton rows={mobile ? [34, 360] : [116, 34, 330]} label="Reading the apps…" />
      )}
      {dialog?.kind === 'shell' ? <ShellDialog containers={dialog.app.containers} onClose={() => setDialog(null)} /> : null}
      {dialog?.kind === 'remove' ? <RemoveAppDialog slug={dialog.app.slug} name={dialog.app.name} linked={Boolean(dialog.app.workingDir) && dialog.app.workingDir !== `/srv/yard/apps/${dialog.app.slug}`} onClose={() => setDialog(null)} /> : null}
    </Page>
  );
}
