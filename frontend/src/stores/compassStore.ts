/**
 * @file compassStore.ts
 * @description Settings, Compass (docs/api/compass.md): the status, read again every 2 s while Compass starts, loads its models or a Compass job runs, and every 30 s otherwise; the switches and the actions, each saying why when it fails.
 * Used by: the Compass settings page.
 */
import { create } from 'zustand';
import { checkCompass, getCompass, removeCompass, requestErrorMessage, setCompassApp, setCompassOn, updateCompass, type CompassStatus } from '@/api';

interface CompassStoreState {
  status: CompassStatus | null;
  error: string | null;
  /** The switch or action that is being sent, so its control can wait. */
  busy: string | null;
  load: () => Promise<void>;
  setOn: (on: boolean) => Promise<void>;
  setApp: (id: string, on: boolean) => Promise<void>;
  /** Looks for a newer release now. */
  check: () => Promise<void>;
  update: () => Promise<void>;
  /** Resolves with the problem in words, or null. */
  remove: (models: boolean) => Promise<string | null>;
}

/** While something moves, the page reads the status often. */
export function isMoving(s: CompassStatus | null): boolean {
  return !!s && (s.state === 'starting' || s.state === 'loading' || !!s.job);
}

export const useCompassStore = create<CompassStoreState>()((set, get) => {
  const act = async (key: string, fn: () => Promise<unknown>, fallback: string) => {
    set({ busy: key, error: null });
    try {
      await fn();
      await get().load();
    } catch (error) {
      set({ error: requestErrorMessage(error, fallback) });
    } finally {
      set({ busy: null });
    }
  };
  return {
    status: null,
    error: null,
    busy: null,

    load: async () => {
      try {
        set({ status: await getCompass() });
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not read Compass.') });
      }
    },

    setOn: (on) => act('on', () => setCompassOn(on), on ? 'Yard could not switch Compass on.' : 'Yard could not switch Compass off.'),

    setApp: (id, on) =>
      act(
        `app:${id}`,
        async () => {
          set({ status: await setCompassApp(id, on) });
        },
        'Yard could not change this app.',
      ),

    check: () => act('check', () => checkCompass(), 'Yard could not look for a new release.'),

    update: () => act('update', () => updateCompass(), 'Yard could not update Compass.'),

    remove: async (models) => {
      try {
        await removeCompass(models);
        await get().load();
        return null;
      } catch (error) {
        return requestErrorMessage(error, 'Yard could not remove Compass.');
      }
    },
  };
});
