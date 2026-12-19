/**
 * @file model.ts
 * @description What an app's own bay picture needs from an app, its spoken label, and the hue that washes the top of its page. Pure, so the words and the wash are testable without a canvas.
 * Used by: pictures/bay (index and canvas), features/apps/AppDetailPage.
 */
import type { App } from '@/api';
import { bayOf, type BayModel } from '@/pictures/kit/model';
import { HUE_NAMES, type HueName } from '@frameer/lib/hues';

export interface AppBayModel {
  bay: BayModel;
  update: boolean;
  /** The crane lifts the top container of a restarting app; `unhealthy` alone does not move. */
  restarting: boolean;
  /** Yard keeps the old version to roll back to: drawn as a faded container at the bay's side. */
  previous: boolean;
  /** Weather over the bay: a light cloud when it needs a look, rain when it failed; null when all is well. */
  weather: 'warn' | 'bad' | null;
}

function weatherOf(app: App): AppBayModel['weather'] {
  const state = bayOf(app).state;
  return state === 'failed' ? 'bad' : state === 'warn' ? 'warn' : null;
}

export function appBayModel(app: App, previous = false): AppBayModel {
  return { bay: bayOf(app), update: !!app.updateAvailable, restarting: app.state === 'restarting', previous, weather: weatherOf(app) };
}

const PLAIN: Partial<Record<App['state'], string>> = {
  unhealthy: 'Some are not healthy.',
  restarting: 'It is restarting.',
  failed: 'It has failed.',
  stopped: 'It is stopped.',
  waiting: 'It is waiting for a disk.',
  updating: 'It is updating.',
  deploying: 'It is deploying.',
  removing: 'It is being removed.',
};

/** "Immich: 4 containers, all running. An update is waiting at the gate." / "Paperless: 4 containers. It is restarting." */
export function bayLabel(app: App): string {
  const n = Math.max(1, Math.min(4, app.containers.length));
  const count = `${n} ${n === 1 ? 'container' : 'containers'}`;
  const state = app.state === 'running' ? `${count}, all running.` : `${count}. ${PLAIN[app.state] ?? ''}`.trim();
  return `${app.name}: ${state}${app.updateAvailable ? ' An update is waiting at the gate.' : ''}`;
}

/** The app's icon hue when it is one of the ten names, else gray. */
export function washHue(app: Pick<App, 'icon'>): HueName {
  return (HUE_NAMES as readonly string[]).includes(app.icon.hue) ? (app.icon.hue as HueName) : 'gray';
}

/** The faint wash at the top of an app's page: it fades in from nothing so it meets the header band without an edge; its own hue, never coral (only Drift's container in the picture is coral). */
export function pageWash(app: Pick<App, 'icon'>): string {
  return `linear-gradient(180deg, transparent 0, color-mix(in srgb, var(--hue-${washHue(app)}-stroke) 10%, transparent) 190px, transparent 440px)`;
}
