/**
 * @file useAppStorage.tsx
 * @description Gives a screen of an app what it keeps (App data and Files, from the storage map, the volumes and the backup jobs), loads what is missing, and the way to start a move: `startMove('files')` opens the move dialog for that part, which the screen renders as `dialog`. The first disk the part could go to is the dialog's starting choice; the dialog lists every disk with the reason for the ones it cannot use.
 * Used by: the Overview tiles, the side panel's Storage section and the Settings tab's Storage card.
 */
import { useEffect, useState, type ReactNode } from 'react';
import type { App, MoveRequest } from '@/api';
import { appFilesRequest, appStateRequest } from '@/lib/moveRequests';
import { useStorageMap } from '@/lib/useStorageMap';
import { useAppPanelStore } from '@/stores/appPanelStore';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { useDisksStore } from '@/stores/disksStore';
import { MovePlanDialog } from '@/ui/moves/MovePlanDialog';
import { storageOf, type AppStorage, type StorageRole } from './appStorage';

export interface AppStorageView extends AppStorage {
  appSlug: string;
  loaded: boolean;
  labelled: boolean;
  /** Opens the move dialog for a part. */
  startMove: (role: StorageRole) => void;
  /** Render this once on the screen: the move dialog while it is open. */
  dialog: ReactNode;
}

export function useAppStorage(app: App): AppStorageView {
  const { map } = useStorageMap();
  const volumes = useAppPanelStore((s) => s.volumes);
  const jobs = useAppPanelStore((s) => s.jobs);
  const disks = useDisksStore((s) => s.list?.disks);
  const placement = useCatalogueStore((s) => s.entries.find((e) => e.id === app.slug)?.placement);
  const [request, setRequest] = useState<MoveRequest | null>(null);
  useEffect(() => {
    void useAppPanelStore.getState().loadData();
    void useAppPanelStore.getState().loadBackups();
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
    if (!useCatalogueStore.getState().loaded) void useCatalogueStore.getState().load();
  }, [app.slug]);

  const storage = storageOf({ app, map, disks, volumes, jobs, placement });
  const startMove = (role: StorageRole) => {
    const first = (role === 'files' ? storage.filesTargets : storage.dataTargets)[0];
    setRequest(role === 'files' ? appFilesRequest(app.slug, first?.serial ?? '') : appStateRequest(app.slug, first?.serial ?? ''));
  };
  return {
    ...storage,
    appSlug: app.slug,
    loaded: map !== null,
    labelled: storage.filesMovable,
    startMove,
    dialog: request ? <MovePlanDialog request={request} onClose={() => setRequest(null)} /> : null,
  };
}
