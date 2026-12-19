/**
 * @file fixtures.ts
 * @description Small builders of apps, alerts, summaries and backup overviews for the yard's tests. Test-only: never imported from app code.
 * Used by: the tests in pictures/yard and features/overview.
 */
import type { Alert, App, AppState, BackupsOverview, HostSummary, JobHealth } from '@/api';

export function app(slug: string, o: Partial<Omit<App, 'containers'>> & { containers?: number } = {}): App {
  const { containers = 1, ...rest } = o;
  return {
    slug,
    name: slug.charAt(0).toUpperCase() + slug.slice(1),
    managed: true,
    kind: 'compose',
    adoptable: false,
    state: 'running' as AppState,
    containers: Array.from({ length: containers }, (_, i) => ({ id: `${slug}${i}` }) as App['containers'][number]),
    healthy: containers,
    usage: null,
    version: '1',
    image: `ghcr.io/example/${slug}:1`,
    hostNetwork: false,
    gpu: false,
    icon: { initials: slug.slice(0, 2), hue: 'blue' },
    ...rest,
  };
}

export function alert(o: Partial<Alert> = {}): Alert {
  return { id: 'a1', rule: 'r', key: 'k', level: 'watch', title: 'Something needs a look', detail: '', link: '', opened: '2026-11-01T10:00:00Z', resolved: '', notified: '', acked: '', ackedBy: '', ...o };
}

export function summary(uptime = 86400 * 3): HostSummary {
  return { hostname: 'orchard', os: 'Ubuntu', kernel: '6', docker: '28.4.0', cpu: { model: 'N100', cores: 4, threads: 4 }, memTotal: 16e9, uptime, interface: 'eth0', speed: 1000, exampleBox: false };
}

/** A backups overview with one job per state; `running-flag` is a job whose `running` flag is set while its status still says waiting. */
export function backups(...states: Array<JobHealth | 'running-flag'>): BackupsOverview {
  return {
    destinations: [],
    uncovered: 0,
    pendingRestore: false,
    recoveryKey: { confirmedAt: null, cloudDestinations: 0, warning: '' },
    jobs: states.map((s, i) => ({ id: `j${i}`, status: { running: s === 'running-flag', status: s === 'running-flag' ? 'waiting' : s } }) as BackupsOverview['jobs'][number]),
  };
}
