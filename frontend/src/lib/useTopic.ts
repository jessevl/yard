/**
 * @file useTopic.ts
 * @description Keeps a realtime subscription for as long as the component that shows its data is mounted: it subscribes on mount, unsubscribes on unmount, and moves when the topic changes (a `null` topic subscribes to nothing). The handler may change on every render without resubscribing.
 * Why: the server sends a topic only while someone listens, so the UI subscribes only to what is on screen.
 * Used by: the Overview, Alerts, Activity, Apps and App detail screens.
 */
import { useEffect, useRef } from 'react';
import { subscribeTopic } from '@/api';

export function useTopic<T>(topic: string | null, onMessage: (data: T) => void): void {
  const handler = useRef(onMessage);
  useEffect(() => {
    handler.current = onMessage;
  });
  useEffect(() => {
    if (!topic) return;
    return subscribeTopic<T>(topic, (data) => handler.current(data));
  }, [topic]);
}
