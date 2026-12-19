/**
 * @file OverviewPage.tsx
 * @description Overview: the host header line, the top cards (when they apply), the attention strip, the yard picture with the four stat tiles in a 2×2 beside it on a wide screen (stacked below it when narrower), then the Apps, Disks, Backups (BackupsCard), Activity and "Reaching your apps" cards (the last from the network and Tailscale stores). It follows `metrics/host`, `metrics/apps`, `alerts`, `activity` and each listed app's topic while it is on screen, so changes show as they happen (host samples every 10 s, apps every 30 s, with live readings every 2 s while it is open; alerts, activity and app topics when they change). On a phone: the yard behind the attention list, the top cards, the 2×2 tiles and the app list.
 * Used by: the / route.
 */
import { useEffect, useMemo } from 'react';
import type { ActivityEntry, AlertEvent, ContainerSample, HostSample, HostSummary } from '@/api';
import { formatBytes, formatUptime } from '@/lib/format';
import { useAppTopics } from '@/lib/useAppTopics';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { useStorageMap } from '@/lib/useStorageMap';
import { useTopic } from '@/lib/useTopic';
import { useActivityStore } from '@/stores/activityStore';
import { useAlertsStore } from '@/stores/alertsStore';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useDisksStore } from '@/stores/disksStore';
import { useHostStore } from '@/stores/hostStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { waitingUpdatesAlert } from './updatesAlert';
import { useNetworkStore } from '@/stores/networkStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';
import { useSettled } from '@/ui/useSettled';
import { AttentionStrip } from './AttentionStrip';
import { ActivityCard, AppList, AppsCard, DisksCard } from './OverviewCards';
import { BackupsCard } from './BackupsCard';
import { OverviewPicture } from './OverviewPicture';
import { ReachCard } from './ReachCard';
import { StatTiles } from './StatTiles';
import { TopCards } from './TopCards';

/** "Ubuntu 24.04.3 LTS · Docker 28.4 · Intel N100, 4 cores · 16 GB · up 23 days"; parts the host did not answer are left out. */
function hostLine(summary: HostSummary): string {
  const docker = summary.docker ? `Docker ${summary.docker.split('.').slice(0, 2).join('.')}` : '';
  const cpu = summary.cpu.model ? `${summary.cpu.model}, ${summary.cpu.cores} ${summary.cpu.cores === 1 ? 'core' : 'cores'}` : '';
  return [summary.os, docker, cpu, summary.memTotal ? formatBytes(summary.memTotal) : '', formatUptime(summary.uptime)].filter(Boolean).join(' · ');
}

function useOverviewData() {
  useEffect(() => {
    void useHostStore.getState().load();
    void useAppsStore.getState().loadList();
    void useAlertsStore.getState().loadAttention();
    void useActivityStore.getState().load(20);
    void useBackupsStore.getState().load();
    void useBackupsStore.getState().loadCoverage();
    void useHostUpdatesStore.getState().load();
    void useNetworkStore.getState().load();
    void useTailscaleStore.getState().load();
  }, []);
  useTopic<HostSample>('metrics/host', (sample) => useHostStore.getState().applySample(sample));
  useTopic<ContainerSample[]>('metrics/apps', (samples) => useAppsStore.getState().applySamples(samples));
  useTopic<AlertEvent>('alerts', (event) => useAlertsStore.getState().applyEvent(event));
  useTopic<ActivityEntry>('activity', (entry) => useActivityStore.getState().applyEntry(entry));
}

export function OverviewPage() {
  useOverviewData();
  const mobile = useIsMobile();
  const summary = useHostStore((s) => s.summary);
  const current = useHostStore((s) => s.current);
  const storage = useHostStore((s) => s.storage);
  const cpuHour = useHostStore((s) => s.cpuHour);
  const netHour = useHostStore((s) => s.netHour);
  const hostError = useHostStore((s) => s.error);
  const list = useAppsStore((s) => s.list);
  const listError = useAppsStore((s) => s.listError);
  const alerts = useAlertsStore((s) => s.attention);
  const updates = useHostUpdatesStore((s) => s.data);
  const updatesFailed = useHostUpdatesStore((s) => s.error);
  // Security updates waiting are said here even before the alert rule's day has passed.
  const attention = useMemo(() => [...alerts, ...waitingUpdatesAlert(updates, alerts)], [alerts, updates]);
  const attentionLoaded = useAlertsStore((s) => s.attentionLoaded);
  const activity = useActivityStore((s) => s.items);
  const activityLoaded = useActivityStore((s) => s.loaded);
  const routes = useNetworkStore((s) => s.routes);
  const networkStatus = useNetworkStore((s) => s.status);
  const networkLoaded = useNetworkStore((s) => s.loaded);
  const networkError = useNetworkStore((s) => s.error);
  const tailscale = useTailscaleStore((s) => s.status);
  // Draw the cards once, when what decides their height has arrived (or failed), so nothing moves afterwards.
  const { map: storageMap, error: storageMapError } = useStorageMap();
  const disksRead = useDisksStore((s) => Boolean(s.list || s.error));
  useEffect(() => {
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, []);
  const backupsRead = useBackupsStore((s) => Boolean((s.overview && s.coverage) || s.error));
  const ready = useSettled(Boolean((summary || hostError) && (list || listError) && attentionLoaded && (updates || updatesFailed) && activityLoaded && networkLoaded && backupsRead && disksRead && (storageMap || storageMapError)));
  const apps = list?.apps ?? [];
  useAppTopics(apps.filter((app) => app.managed).map((app) => app.slug));

  const name = summary?.hostname || 'This server';
  const line = summary ? hostLine(summary) : 'Reading the host…';
  const sub = summary?.exampleBox ? `${line} · example box` : line;
  const tiles = { sample: current, summary, storage, cpuHour, netHour };

  if (mobile) {
    return (
      <Page testId="overview">
        <PageHeader title={name} sub={summary ? `${name} · ${formatUptime(summary.uptime)} · ${list?.counts.all ?? 0} apps` : 'Reading the host…'} />
        <ErrorLine message={hostError ?? listError} />
        {ready ? (
          <>
            <OverviewPicture mobile />
            <div className="relative z-[1] empty:hidden">
              <AttentionStrip alerts={attention} compact />
            </div>
            <TopCards />
            <StatTiles compact {...tiles} />
            <AppList apps={apps} />
          </>
        ) : (
          <PageSkeleton rows={[230, 120, 190, 260]} label="Reading the server…" />
        )}
      </Page>
    );
  }

  return (
    <Page testId="overview">
      <PageHeader title={name} sub={sub} />
      <ErrorLine message={hostError ?? listError} />
      {ready ? (
        <>
        <AttentionStrip alerts={attention} />
        <TopCards />
        <div className="grid gap-3 lg:grid-cols-2">
          <OverviewPicture mobile={false} />
          <StatTiles beside {...tiles} />
        </div>
        {/* 520 px: the Apps table needs 480 px plus the card's padding, so it sits beside Disks only when it does not scroll sideways. */}
        <div className="grid items-start gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,520px),1fr))]">
          <AppsCard apps={apps} total={list?.counts.all ?? 0} containers={list?.totals.containers ?? 0} />
          <div className="flex min-w-0 flex-col gap-3">
            <DisksCard storage={storage} />
            <BackupsCard />
          </div>
        </div>
        <div className="grid items-start gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,440px),1fr))]">
          <ActivityCard items={activity} loaded={activityLoaded} />
          <ReachCard routes={routes} status={networkStatus} tailscale={tailscale} loaded={networkLoaded} error={networkError} />
        </div>
        </>
      ) : (
        <PageSkeleton rows={[120, [330, 330], 380, 230]} label="Reading the server…" />
      )}
    </Page>
  );
}
