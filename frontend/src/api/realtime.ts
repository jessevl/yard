/**
 * @file realtime.ts
 * @description Live data: one subscription to a custom PocketBase realtime topic (`metrics/host`, `metrics/apps`, `alerts`, `activity`, `apps/<slug>`). PocketBase keeps one SSE connection for all topics and sends the auth token when it subscribes; the server only delivers these topics to admins.
 * Why a wrapper: the SDK's subscribe is async, and a screen may leave before it resolves. The returned function is synchronous and safe to call at any time, so an effect's cleanup always unsubscribes, even from a subscription that has not finished starting.
 * Used by: lib/useTopic and the stores that keep live data.
 */
import { pb } from './client';

type Unsubscribe = () => void;

/** Subscribes to a topic; each message's JSON body is handed to `onMessage`. Returns the unsubscribe function. */
export function subscribeTopic<T>(topic: string, onMessage: (data: T) => void): Unsubscribe {
  let closed = false;
  let release: (() => Promise<void>) | null = null;
  const drop = (off: () => Promise<void>) => {
    off().catch(() => undefined);
  };

  pb.realtime
    .subscribe(topic, (data: T) => {
      if (!closed) onMessage(data);
    })
    .then((off) => {
      if (closed) drop(off);
      else release = off;
    })
    // A failed subscription leaves the screen on its last fetch; the next visit tries again.
    .catch(() => undefined);

  return () => {
    if (closed) return;
    closed = true;
    if (release) drop(release);
  };
}
