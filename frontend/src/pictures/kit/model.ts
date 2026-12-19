/**
 * @file model.ts
 * @description What a bay (one app's stack of containers) needs from an app: its colour, how many containers, and which light it shows. Pure, so the pictures stay testable without stores.
 * Used by: pictures/kit/pieces.ts, the yard and app-page pictures.
 */
import type { App, AppState } from '@/api';
import { colourKeyOf, type ColourKey } from './palette';

export type BayState = 'running' | 'warn' | 'failed' | 'busy' | 'stopped';

export interface BayModel {
  slug: string;
  name: string;
  colour: ColourKey;
  containers: number;
  state: BayState;
  update: boolean;
}

const STATE: Record<AppState, BayState> = {
  running: 'running',
  unhealthy: 'warn',
  restarting: 'warn',
  failed: 'failed',
  updating: 'busy',
  deploying: 'busy',
  removing: 'busy',
  stopped: 'stopped',
  waiting: 'warn',
};

export function bayState(app: App): BayState {
  return STATE[app.state] ?? 'running';
}

export function bayOf(app: App): BayModel {
  return {
    slug: app.slug,
    name: app.name,
    colour: colourKeyOf(app),
    containers: Math.max(1, Math.min(4, app.containers.length)),
    state: bayState(app),
    update: !!app.updateAvailable,
  };
}
