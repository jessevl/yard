/**
 * @file status.test.ts
 * @description Every state maps to a named hue and an icon or word: never color alone, never coral.
 */
import { describe, expect, it } from 'vitest';
import { activityStatus, alertStatus, appStatus, containerStatus, engineStatus, TONE_HUE } from './status';

describe('status mapping', () => {
  it('maps app states to Drift hues and icons', () => {
    expect(appStatus('running')).toEqual({ tone: 'ok', icon: 'dot', label: 'Running' });
    expect(appStatus('failed')).toEqual({ tone: 'bad', icon: 'x', label: 'Failed' });
    expect(appStatus('unhealthy')).toEqual({ tone: 'warn', icon: 'heart', label: 'Unhealthy' });
    expect(appStatus('restarting')).toEqual({ tone: 'warn', icon: 'restart', label: 'Restarting' });
    expect(appStatus('updating')).toEqual({ tone: 'info', icon: 'spin', label: 'Updating' });
    expect(appStatus('deploying')).toEqual({ tone: 'info', icon: 'spin', label: 'Deploying' });
    expect(appStatus('removing')).toEqual({ tone: 'neutral', icon: 'spin', label: 'Removing' });
    expect(appStatus('stopped')).toEqual({ tone: 'neutral', icon: 'stop', label: 'Stopped' });
  });

  it('names an unknown state in gray instead of hiding it', () => {
    expect(appStatus('migrating')).toEqual({ tone: 'neutral', icon: 'dot', label: 'Migrating' });
  });

  it('tells healthy, starting and how a container failed', () => {
    const base = { exitCode: 0, oomKilled: false };
    expect(containerStatus({ ...base, condition: 'running', health: 'healthy' })).toMatchObject({ tone: 'ok', icon: 'heart', label: 'Healthy' });
    expect(containerStatus({ ...base, condition: 'running', health: '' })).toMatchObject({ tone: 'ok', label: 'Running' });
    expect(containerStatus({ ...base, condition: 'running', health: 'starting' })).toMatchObject({ tone: 'info', label: 'Starting' });
    expect(containerStatus({ condition: 'failed', health: '', exitCode: 1, oomKilled: false })).toMatchObject({ tone: 'bad', label: 'Exited (1)' });
    expect(containerStatus({ condition: 'failed', health: '', exitCode: 137, oomKilled: true })).toMatchObject({ tone: 'bad', label: 'Out of memory' });
  });

  it('maps engine rows, alerts and activity', () => {
    expect(engineStatus('running', 'unhealthy')).toMatchObject({ tone: 'warn', label: 'Unhealthy' });
    expect(engineStatus('exited', '')).toMatchObject({ tone: 'neutral', icon: 'stop' });
    expect(alertStatus('failed')).toMatchObject({ tone: 'bad', icon: 'x' });
    expect(alertStatus('watch')).toMatchObject({ tone: 'warn', icon: 'alert' });
    expect(alertStatus('failed', true)).toMatchObject({ tone: 'ok', label: 'Resolved' });
    expect(activityStatus('info')).toMatchObject({ tone: 'neutral' });
  });

  it('uses the named hues, and coral is not one of them', () => {
    expect(TONE_HUE).toEqual({ ok: 'green', warn: 'orange', bad: 'red', info: 'blue', neutral: 'gray' });
  });
});
