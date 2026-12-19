/**
 * @file status.ts
 * @description How a state is shown: a tone from Drift's named hues, an icon and a word. Green is OK, orange is watch, red is failed, blue is info and gray is neutral; coral is never a status. Every state has a word, so color is never the only cue.
 * Used by: StatusChip, StatusDot and the screens that show app, container, alert and activity states.
 */
import type { ActivityLevel, AlertLevel, AppState, Container } from '@/api';

export type Tone = 'ok' | 'warn' | 'bad' | 'info' | 'neutral';

export type StatusIcon = 'dot' | 'spin' | 'check' | 'heart' | 'alert' | 'x' | 'up' | 'restart' | 'stop';

export interface Status {
  tone: Tone;
  icon: StatusIcon;
  label: string;
}

/** The named hue of each tone (styles/hues.css). */
export const TONE_HUE: Record<Tone, string> = { ok: 'green', warn: 'orange', bad: 'red', info: 'blue', neutral: 'gray' };

const APP: Record<AppState, Status> = {
  running: { tone: 'ok', icon: 'dot', label: 'Running' },
  failed: { tone: 'bad', icon: 'x', label: 'Failed' },
  unhealthy: { tone: 'warn', icon: 'heart', label: 'Unhealthy' },
  restarting: { tone: 'warn', icon: 'restart', label: 'Restarting' },
  updating: { tone: 'info', icon: 'spin', label: 'Updating' },
  deploying: { tone: 'info', icon: 'spin', label: 'Deploying' },
  removing: { tone: 'neutral', icon: 'spin', label: 'Removing' },
  stopped: { tone: 'neutral', icon: 'stop', label: 'Stopped' },
  waiting: { tone: 'warn', icon: 'alert', label: 'Waiting for disk' },
};

/** An app's state as one chip. An unknown state from a newer server reads as itself, in gray. */
export function appStatus(state: AppState | string, waitingFor?: readonly string[]): Status {
  // A waiting app names its disks: "Waiting for disk data1", "Waiting for disks data1 and data2".
  if (state === 'waiting' && waitingFor && waitingFor.length > 0) {
    const names = waitingFor.length > 1 ? `${waitingFor.slice(0, -1).join(', ')} and ${waitingFor[waitingFor.length - 1]}` : waitingFor[0];
    return { ...APP.waiting, label: `Waiting for disk${waitingFor.length > 1 ? 's' : ''} ${names}` };
  }
  return APP[state as AppState] ?? { tone: 'neutral', icon: 'dot', label: state ? state[0]?.toUpperCase() + state.slice(1) : 'Unknown' };
}

/** A container's state: a running one says whether its check passes; a failed one says how it ended. */
export function containerStatus(container: Pick<Container, 'condition' | 'health' | 'exitCode' | 'oomKilled'>): Status {
  if (container.condition === 'running' && container.health === 'healthy') return { tone: 'ok', icon: 'heart', label: 'Healthy' };
  if (container.condition === 'running' && container.health === 'starting') return { tone: 'info', icon: 'heart', label: 'Starting' };
  if (container.condition === 'failed') {
    return { tone: 'bad', icon: 'x', label: container.oomKilled ? 'Out of memory' : `Exited (${container.exitCode})` };
  }
  return appStatus(container.condition);
}

/** A row of the Docker containers page, from the engine's state and health. */
export function engineStatus(state: string, health: string): Status {
  if (state === 'running' && health === 'unhealthy') return APP.unhealthy;
  if (state === 'running' && health === 'healthy') return { tone: 'ok', icon: 'heart', label: 'Healthy' };
  if (state === 'running') return APP.running;
  if (state === 'restarting') return APP.restarting;
  if (state === 'dead') return APP.failed;
  if (state === 'paused') return { tone: 'neutral', icon: 'stop', label: 'Paused' };
  if (state === 'created') return { tone: 'neutral', icon: 'stop', label: 'Created' };
  return { tone: 'neutral', icon: 'stop', label: 'Exited' };
}

/** An alert's level, or Resolved once it cleared. */
export function alertStatus(level: AlertLevel, resolved = false): Status {
  if (resolved) return { tone: 'ok', icon: 'check', label: 'Resolved' };
  return level === 'failed' ? { tone: 'bad', icon: 'x', label: 'Failed' } : { tone: 'warn', icon: 'alert', label: 'Watch' };
}

/** An activity entry's level. */
export function activityStatus(level: ActivityLevel): Status {
  if (level === 'failed') return { tone: 'bad', icon: 'x', label: 'Failed' };
  if (level === 'watch') return { tone: 'warn', icon: 'alert', label: 'Watch' };
  return { tone: 'neutral', icon: 'dot', label: 'Info' };
}

/** A disk's SMART verdict as a chip: Healthy, Watch, Failing, or gray when the disk gives no health data. */
export function diskHealthStatus(health: 'ok' | 'watch' | 'failed' | 'unknown'): Status {
  switch (health) {
    case 'ok':
      return { tone: 'ok', icon: 'check', label: 'Healthy' };
    case 'watch':
      return { tone: 'warn', icon: 'alert', label: 'Watch' };
    case 'failed':
      return { tone: 'bad', icon: 'x', label: 'Failing' };
    default:
      return { tone: 'neutral', icon: 'dot', label: 'No health data' };
  }
}
