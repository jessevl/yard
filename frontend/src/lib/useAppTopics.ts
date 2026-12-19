/**
 * @file useAppTopics.ts
 * @description Follows `apps/<slug>` for every app on screen, so a container that starts, stops, crashes or turns unhealthy changes its app's row at once. The subscriptions move with the list and end when the screen goes.
 * Used by: the Overview's Apps card and the Apps page.
 */
import { useEffect } from 'react';
import { subscribeTopic, type AppMessage } from '@/api';
import { useAppsStore } from '@/stores/appsStore';

export function useAppTopics(slugs: readonly string[]): void {
  const key = [...slugs].sort().join(',');
  useEffect(() => {
    if (!key) return;
    const offs = key.split(',').map((slug) => subscribeTopic<AppMessage>(`apps/${slug}`, (message) => useAppsStore.getState().applyApp(message)));
    return () => offs.forEach((off) => off());
  }, [key]);
}
