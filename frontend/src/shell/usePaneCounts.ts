/**
 * @file usePaneCounts.ts
 * @description The counts at the end of the panes' rows: Apps (Yard's apps, and Docker's containers, images, volumes and networks), Storage, Backups (a warning), Network (the routes, with Yard's own name, as listed on the page) and Host (the server's updates waiting, beside Updates, as the settings kit's badge). They are read once when the pane first shows and follow the stores after that.
 * Used by: SectionPane.
 */
import { useEffect } from 'react';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useDisksStore } from '@/stores/disksStore';
import { useDockerStore } from '@/stores/dockerStore';
import { useFoldersStore } from '@/stores/foldersStore';
import { useNetworkStore } from '@/stores/networkStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { useMovesStore } from '@/stores/movesStore';
import { runningCount } from '@/lib/moveText';
import { useTopic } from '@/lib/useTopic';
import type { BackupJob, Move } from '@/api';
import type { PageId, SectionId } from './sections';

/** Jobs the Backups row flags: enabled ones whose last run failed or that are overdue (waiting on a destination). */
export function backupsNeedingAttention(jobs: readonly BackupJob[]): number {
  return jobs.filter((job) => job.enabled && (job.status.status === 'failed' || job.status.status === 'waiting')).length;
}

/** Pages whose count is a warning (shown in the warn hue with a word for screen readers), not a plain total. */
export const WARN_COUNTS: readonly PageId[] = ['backups'];

export function usePaneCounts(section: SectionId): Partial<Record<PageId, number>> {
  const list = useAppsStore((s) => s.list);
  const df = useDockerStore((s) => s.df);
  const networks = useDockerStore((s) => s.pages.networks);
  const containerList = useDockerStore((s) => s.pages.containers);
  const apps = section === 'apps';
  const storage = section === 'storage';
  const disks = useDisksStore((s) => s.list);
  const folders = useFoldersStore((s) => s.folders);
  const moves = useMovesStore((s) => s.moves);
  const backups = useBackupsStore((s) => s.overview);
  const backupsSection = section === 'backups';
  const networkSection = section === 'network';
  const routes = useNetworkStore((s) => s.routes);
  const routesLoaded = useNetworkStore((s) => s.loaded);
  const yardHost = useNetworkStore((s) => s.yardHost);
  const hostSection = section === 'host';
  const hostUpdates = useHostUpdatesStore((s) => s.data?.counts.total);

  useEffect(() => {
    if (!apps) return;
    const apps_ = useAppsStore.getState();
    const docker = useDockerStore.getState();
    if (!apps_.list) void apps_.loadList();
    if (!docker.df) void docker.loadDF();
    if (!docker.pages.containers) void docker.load('containers');
    if (!docker.pages.networks) void docker.load('networks');
  }, [apps]);

  useEffect(() => {
    if (!backupsSection) return;
    if (!useBackupsStore.getState().overview) void useBackupsStore.getState().load();
  }, [backupsSection]);

  useEffect(() => {
    if (!hostSection) return;
    if (!useHostUpdatesStore.getState().data) void useHostUpdatesStore.getState().load();
  }, [hostSection]);

  useEffect(() => {
    if (!networkSection) return;
    if (!useNetworkStore.getState().loaded) void useNetworkStore.getState().load();
  }, [networkSection]);

  useEffect(() => {
    if (!storage) return;
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
    if (!useFoldersStore.getState().folders) void useFoldersStore.getState().load();
    if (!useMovesStore.getState().moves) void useMovesStore.getState().load();
  }, [storage]);
  useTopic<Move>('moves', (move) => {
    if (storage) useMovesStore.getState().apply(move);
  });

  if (storage) {
    const managed = disks?.disks.filter((d) => d.role !== 'ignored' && !d.new).length;
    const running = moves ? runningCount(moves) : 0;
    return { storage: managed, folders: folders?.length, moves: running > 0 ? running : undefined };
  }
  if (backupsSection) {
    const needing = backups ? backupsNeedingAttention(backups.jobs) : 0;
    return { backups: needing > 0 ? needing : undefined };
  }
  if (hostSection) return { host: hostUpdates ? hostUpdates : undefined };
  if (networkSection) return { network: routesLoaded ? routes.length + (yardHost ? 1 : 0) : undefined };
  if (!apps) return {};
  return {
    apps: list ? list.counts.all : undefined,
    updates: list && list.counts.updates > 0 ? list.counts.updates : undefined,
    // The list's own count, so the pane and the page agree (system df also counts containers the list leaves out).
    containers: containerList?.counts.total ?? df?.containers.count,
    images: df?.images.count,
    volumes: df?.volumes.count,
    networks: networks?.counts.total,
  };
}
