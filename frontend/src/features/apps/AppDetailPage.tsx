/**
 * @file AppDetailPage.tsx
 * @description App detail: the app's icon, name and what it is, how many containers are healthy, Open, Start or Stop, Restart and a "…" menu in the header, a note when Yard didn't start it, and the tabs Overview (with updates), Logs, Compose, Settings and History (updates and rollbacks). Settings says when it arrives. An app that is deploying, updating or being removed says so in a banner. The side panel holds the app's actions; Shell and Remove open dialogs, and an app Yard did not start offers adoption. The side panel shows the app's links, data and updates. Under the header sits the app's own bay, and the page's top takes a faint wash of the app's icon hue. It follows `apps/<slug>` and `metrics/apps` while open.
 * Used by: the /apps/$slug route.
 */
import { useEffect, useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import type { App, AppMessage, ContainerSample } from '@/api';
import { ArrowUp, Box, Loader2 } from '@/icons/chrome';
import { useTopic } from '@/lib/useTopic';
import { pageWash } from '@/pictures/bay/model';
import { AppLink } from '@frameer/shell/AppLink';
import { PanelContent, StageCrumb } from '@frameer/shell/StageParts';
import { useAppsStore } from '@/stores/appsStore';
import { useComposeStore } from '@/stores/composeStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { AppIcon, Banner, CORAL_BUTTON, OUTLINE_BUTTON, Tabs } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { StatusDot } from '@/ui/StatusChip';
import { appStatus } from '@/ui/status';
import { AdoptDialog } from './AdoptDialog';
import { AppHeaderActions } from './AppHeaderActions';
import { NotInYard } from './NotInYard';
import { AppOverviewTab } from './AppOverviewTab';
import { AppPicture } from './AppPicture';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { AppPanel } from './AppPanel';
import { ComposeTab } from './compose/ComposeTab';
import { LogsView } from './LogsView';
import { RemoveAppDialog } from './RemoveAppDialog';
import { SettingsTab } from './settings/SettingsTab';
import { ShellDialog } from './terminal/ShellDialog';
import { HistoryTab } from './updates/HistoryTab';
import { RollbackDialog } from './updates/RollbackDialog';
import { ReviewUpdateDialog } from './updates/ReviewUpdateDialog';

type TabId = 'overview' | 'logs' | 'compose' | 'settings' | 'history';

const TABS: readonly { id: TabId; label: string }[] = [
  { id: 'overview', label: 'Overview' },
  { id: 'logs', label: 'Logs' },
  { id: 'compose', label: 'Compose' },
  { id: 'settings', label: 'Settings' },
  { id: 'history', label: 'History' },
];

const BUSY: Partial<Record<string, string>> = {
  deploying: 'Deploying: Yard is starting this app’s containers. The first start can take a few minutes while images download.',
  updating: 'Updating: Yard is pulling new images and waiting for the app to be healthy. If it is not, the old images come back.',
  removing: 'Removing: Yard is stopping this app and cleaning up.',
};

type Dialog = { kind: 'shell'; containerId?: string } | { kind: 'remove' } | { kind: 'adopt' } | { kind: 'review' } | { kind: 'rollback' } | { kind: 'discard'; to: TabId } | null;

export function AppDetailPage({ slug }: { slug: string }) {
  const mobile = useIsMobile();
  const app = useAppsStore((s) => s.detail[slug]);
  const error = useAppsStore((s) => s.detailError[slug]);
  const cpuDay = useAppsStore((s) => s.cpuDay[slug]);
  const updateState = useUpdatesStore((s) => s.states[slug]);
  // How many images change; unknown until the check is read, so the banner can already show from the app's own flag.
  const changing = updateState ? updateState.images.filter((i) => i.available).length : null;
  const rollbackRun = useUpdatesStore((s) => s.history[slug]?.find((r) => r.canRollback));
  const [tab, setTab] = useState<TabId>('overview');
  const [logService, setLogService] = useState('');
  const [removed, setRemoved] = useState(false);
  const [dialog, setDialog] = useState<Dialog>(null);
  const router = useRouter();
  const hasApp = Boolean(app);

  useEffect(() => {
    void useAppsStore.getState().loadApp(slug);
    void useUpdatesStore.getState().loadRoutes();
    void useUpdatesStore.getState().loadState(slug);
  }, [slug]);
  useEffect(() => {
    const current = useAppsStore.getState().detail[slug];
    if (hasApp && current) void useAppsStore.getState().loadCpuDay(current);
  }, [slug, hasApp]);
  useTopic<AppMessage>(`apps/${slug}`, (message) => {
    useAppsStore.getState().applyApp(message);
    setRemoved('removed' in message);
  });
  useTopic<ContainerSample[]>('metrics/apps', (samples) => useAppsStore.getState().applySamples(samples));

  if (!app) {
    return (
      <Page testId="app-detail">
        <StageCrumb label={slug} />
        <ErrorLine message={error} />
        {error ? (
          <EmptyState kind="search" title="No app by that name" action={<AppLink href="/apps" className={OUTLINE_BUTTON}>All apps</AppLink>}>
            Docker has no app called “{slug}” on this server.
          </EmptyState>
        ) : (
          <EmptyState kind="search" size="compact">
            Reading the app from Docker…
          </EmptyState>
        )}
      </Page>
    );
  }

  const status = appStatus(app.state, app.waitingFor);
  const n = app.containers.length;
  const sub = `${madeWith(app)} · ${n} ${n === 1 ? 'container' : 'containers'}`;

  return (
    <div data-testid="app-wash" style={{ backgroundImage: pageWash(app) }}>
    <Page testId="app-detail">
      <StageCrumb label={app.name} />
      <PanelContent title={app.name}>
        <AppPanel app={app} onShell={() => setDialog({ kind: 'shell' })} onRemove={() => setDialog({ kind: 'remove' })} />
      </PanelContent>
      <PageHeader
        title={app.name}
        icon={<AppIcon initials={app.icon.initials} hue={app.icon.hue} size="lg" muted={app.state === 'stopped'} app={app} />}
        sub={
          <span className="inline-flex flex-wrap items-center gap-2 font-normal">
            {sub}
          </span>
        }
        actions={
          <div className="flex flex-wrap items-center gap-2">
          {mobile ? null : <AppPicture app={app} compact />}
          <span className="inline-flex h-8 items-center gap-[7px] rounded-full border border-[var(--line-2)] bg-[var(--paper)] pl-2.5 pr-3 text-[13px] font-medium text-[var(--ink)]" data-testid="health-pill">
            {status.icon === 'spin' ? <Loader2 className="h-3.5 w-3.5 flex-shrink-0 motion-safe:animate-spin" aria-hidden="true" /> : <StatusDot tone={status.tone} />}
            {app.state === 'running' ? `${app.healthy} of ${n} healthy` : status.label}
          </span>
          <AppHeaderActions
            app={app}
            on={{
              onShell: () => setDialog({ kind: 'shell' }),
              onRemove: () => setDialog({ kind: 'remove' }),
              onAdopt: () => setDialog({ kind: 'adopt' }),
              onReview: () => setDialog({ kind: 'review' }),
              onRollback: () => setDialog({ kind: 'rollback' }),
              onLogs: () => {
                setLogService('');
                setTab('logs');
              },
            }}
          />
          </div>
        }
      />
      {mobile ? <AppPicture app={app} /> : null}
      {removed ? <ErrorLine message="This app’s last container is gone from Docker." /> : null}
      {BUSY[app.state] ? (
        <Banner tone="info" label={status.label} icon={<Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden="true" />} title={status.label}>
          {BUSY[app.state]?.replace(/^[A-Za-z]+: /, '')}
        </Banner>
      ) : null}
      {app.managed ? null : (
        <Banner
          tone="info"
          label="Not started by Yard"
          icon={<Box className="h-4 w-4" aria-hidden="true" />}
          title="Yard didn’t start this app"
          action={
            app.adoptable ? (
              <button type="button" className={CORAL_BUTTON} onClick={() => setDialog({ kind: 'adopt' })}>
                Adopt
              </button>
            ) : undefined
          }
        >
          {app.adoptable ? `Its files are in ${app.workingDir}. Adopt it to manage, update and back it up here; nothing restarts.` : 'Yard shows it and its logs. Only apps started from one folder can be adopted.'}
        </Banner>
      )}
      {app.managed && (updateState?.available ?? app.updateAvailable) && tab === 'overview' ? (
        <Banner
          tone="info"
          label="Update available"
          icon={<ArrowUp className="h-4 w-4" aria-hidden="true" />}
          title={`A newer version of ${app.name} is available`}
          action={
            <button type="button" className={OUTLINE_BUTTON} disabled={!updateState} onClick={() => setDialog({ kind: 'review' })}>
              Review update
            </button>
          }
        >
          {changing === null ? 'Yard backs up first' : `${changing} ${changing === 1 ? 'image changes' : 'images change'}. Yard backs up first`} when a destination is set up, and goes back to the old images if the app does not come up healthy.
        </Banner>
      ) : null}
      <Tabs idPrefix="app" label="App sections" current={tab} onChange={(next) => {
          const draft = useComposeStore.getState();
          const unsaved = (tab === 'compose' || tab === 'settings') && next !== tab && (draft.compose !== draft.saved || Object.keys(draft.edits).length > 0);
          if (unsaved) setDialog({ kind: 'discard', to: next });
          else setTab(next);
        }} tabs={TABS} />
      <div id="app-panel" role="tabpanel" aria-labelledby={`app-tab-${tab}`}>
        {tab === 'overview' ? <AppOverviewTab app={app} cpuDay={cpuDay} onOpenLogs={(service) => {
              setLogService(service ?? '');
              setTab('logs');
            }} onShell={(containerId) => setDialog({ kind: 'shell', containerId })} /> : null}
        {tab === 'logs' ? <LogsView app={app} initialService={logService} /> : null}
        {tab === 'compose' ? app.managed ? <ComposeTab app={app} /> : <NotInYard app={app} what="compose file" /> : null}
        {tab === 'settings' ? <SettingsTab app={app} /> : null}
        {tab === 'history' ? <HistoryTab app={app} /> : null}
      </div>
      {dialog?.kind === 'discard' ? (
        <ConfirmDialog
          title="Leave without saving"
          actionLabel="Discard the changes"
          onConfirm={async () => {
            setTab(dialog.to);
            return null;
          }}
          onClose={() => setDialog(null)}
        >
          <p>You changed this app’s compose file or settings and have not saved them. They are lost if you leave this tab; the app keeps running as it is.</p>
        </ConfirmDialog>
      ) : null}
      {dialog?.kind === 'review' && updateState ? <ReviewUpdateDialog slug={app.slug} name={app.name} state={updateState} onClose={() => setDialog(null)} /> : null}
      {dialog?.kind === 'rollback' && rollbackRun ? <RollbackDialog slug={app.slug} name={app.name} run={rollbackRun} onClose={() => setDialog(null)} /> : null}
      {dialog?.kind === 'shell' ? <ShellDialog containers={app.containers} initialId={dialog.containerId} onClose={() => setDialog(null)} /> : null}
      {dialog?.kind === 'remove' ? <RemoveAppDialog slug={app.slug} name={app.name} mounts={app.containers.flatMap((c) => c.mounts ?? [])} linked={Boolean(app.workingDir) && app.workingDir !== `/srv/yard/apps/${app.slug}`} onClose={() => setDialog(null)} /> : null}
      {dialog?.kind === 'adopt' ? (
        <AdoptDialog
          app={app}
          onClose={() => setDialog(null)}
          onAdopted={(adopted) => {
            setDialog(null);
            void useAppsStore.getState().loadList();
            router.history.push(`/apps/${adopted}`);
          }}
        />
      ) : null}
    </Page>
    </div>
  );
}

/** How the app came to be, in the words of the way the person made it. */
function madeWith(app: App): string {
  if (app.kind !== 'compose') return 'Started with docker run';
  if (app.source === 'single') return 'Made with the single-container form';
  if (app.source === 'adopted') return 'Brought into Yard';
  return 'Made from a compose file';
}
