/**
 * @file useYardModel.ts
 * @description The yard's model from the stores Overview already fills (apps, open alerts, the host summary, the backups overview, the offline flags of a host or Yard restart, the hovered row). It loads nothing; `working` also counts app actions and host jobs; the memo keeps the model's identity while its inputs hold, so the picture repaints only when something it shows changed.
 * Used by: features/overview/OverviewPicture.tsx and any screen that shows the yard.
 */
import { useMemo } from 'react';
import { useYardWorking } from '@/lib/useYardWorking';
import { useAlertsStore } from '@/stores/alertsStore';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useHostStore } from '@/stores/hostStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { usePictureStore } from '@/stores/pictureStore';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { yardModel, type YardModel } from './model';

export function useYardModel(): YardModel {
  const apps = useAppsStore((s) => s.list?.apps ?? null);
  const alerts = useAlertsStore((s) => s.attention);
  const summary = useHostStore((s) => s.summary);
  const backups = useBackupsStore((s) => s.overview);
  const hostOffline = useHostUpdatesStore((s) => s.offline);
  const yardOffline = useYardUpdateStore((s) => s.offline);
  const hovered = usePictureStore((s) => s.hoveredApp);
  // The model knows busy bays and a running backup; the screen also knows app actions and host jobs.
  const working = useYardWorking();
  return useMemo(
    () => {
      const model = yardModel({ apps, alerts, summary, backups, offline: hostOffline || yardOffline, hovered });
      return working && !model.working ? { ...model, working } : model;
    },
    [apps, alerts, summary, backups, hostOffline, yardOffline, hovered, working],
  );
}
