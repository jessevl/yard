/**
 * @file DeployProgress.test.tsx
 * @description The done screen of a deploy: "Open the app" opens the app itself in a new tab, "See it in Yard" goes to its page; the job's own "Started <kind>." line never shows.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useJobsStore } from '@/stores/jobsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { DeployProgress } from './DeployProgress';

vi.mock('@frameer/shell/useShellMode', () => ({ useIsMobile: () => false }));
vi.mock('@/lib/useJob', async (original) => ({
  ...(await original<typeof import('@/lib/useJob')>()),
  useJob: () => ({ job: { id: 'j', status: 'succeeded', progress: 100, message: '' }, lines: ['2026-12-01T10:00:00Z Started app.deploy.', '2026-12-01T10:00:01Z $ docker compose pull'] }),
}));

const mealie = { slug: 'mealie3', name: 'Mealie', webPort: 9926, containers: [{ ports: [{ public: 9926, private: 9000, proto: 'tcp', loopback: false }] }] } as unknown as App;

beforeEach(() => {
  useJobsStore.setState({ jobs: {}, actions: {} });
  useAppsStore.setState({ detail: { mealie3: mealie }, loadApp: vi.fn() } as never);
  useUpdatesStore.setState({ routes: { mealie3: [] }, names: { proxyRunning: false, namesReady: false }, loadRoutes: vi.fn() } as never);
});

describe('DeployProgress done screen', () => {
  it('opens the app where it answers and offers the Yard page second', () => {
    const onOpen = vi.fn();
    render(<DeployProgress jobId="j" compose="services: {}" title="Deploying Mealie" slug="mealie3" onOpen={onOpen} onBack={() => undefined} />);
    const open = screen.getByRole('link', { name: /Open the app/ });
    expect(open).toHaveAttribute('href', `http://${window.location.hostname}:9926`);
    expect(open).toHaveAttribute('target', '_blank');
    fireEvent.click(screen.getByRole('button', { name: 'See it in Yard' }));
    expect(onOpen).toHaveBeenCalled();
  });

  it('keeps the log free of the job kind line', () => {
    render(<DeployProgress jobId="j" compose="services: {}" title="Deploying Mealie" slug="mealie3" onOpen={() => undefined} onBack={() => undefined} />);
    expect(screen.getByTestId('job-log').textContent).toBe('$ docker compose pull');
  });
});
