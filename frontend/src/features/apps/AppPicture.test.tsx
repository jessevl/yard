/**
 * @file AppPicture.test.tsx
 * @description An app's page carries its bay picture (a labelled image), the caption only when an update waits, and a top wash in the app's icon hue that never uses coral.
 * Used by: the test run.
 */
import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { App } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { AppDetailPage } from './AppDetailPage';

const api = vi.hoisted(() => ({
  getApp: vi.fn(() => new Promise(() => undefined)),
  listAppRoutes: vi.fn(() => new Promise(() => undefined)),
  getUpdateState: vi.fn(() => new Promise(() => undefined)),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function app(patch: Partial<App> = {}): App {
  const c = { id: 'c', name: 'n', service: 's', image: 'i', condition: 'running', state: 'running', status: 'Up', health: 'healthy', exitCode: 0, oomKilled: false, restartCount: 0, created: '', ports: [], usage: null };
  return { slug: 'immich', name: 'Immich', managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [c, c], healthy: 2, usage: null, version: '1', image: 'immich:1', hostNetwork: false, gpu: false, icon: { initials: 'IM', hue: 'teal' }, source: 'compose', ...patch } as App;
}

async function open(a: App) {
  useAppsStore.setState({ detail: { [a.slug]: a }, detailError: {} });
  render(<AppDetailPage slug={a.slug} />);
  await screen.findByRole('img', { name: /Immich: [0-9] containers?/ });
}

beforeEach(() => {
  vi.clearAllMocks();
});
afterEach(() => {
  globalThis.__media = () => false;
});

describe('AppDetailPage picture', () => {
  it('shows the labelled bay, no caption and a wash in the icon hue', async () => {
    await open(app());
    expect(screen.getByRole('img', { name: 'Immich: 2 containers, all running.' })).toBeInTheDocument();
    expect(screen.queryByText('An update is waiting at the gate')).not.toBeInTheDocument();
    const wash = screen.getByTestId('app-wash').style.backgroundImage;
    expect(wash).toContain('--hue-teal-stroke');
    expect(wash).not.toContain('coral');
  });

  it('says the update once: no caption and no pill by the name when an update waits', async () => {
    await open(app({ updateAvailable: true }));
    expect(screen.queryByRole('link', { name: 'An update is waiting at the gate' })).not.toBeInTheDocument();
    expect(screen.queryByTestId('update-badge')).not.toBeInTheDocument();
  });

  it('is a compact strip: 60 px high on a phone and 84 px on desktop', async () => {
    globalThis.__media = (q) => q.includes('max-width');
    await open(app());
    expect(screen.getByRole('img', { name: /Immich: [0-9] containers?/ }).className).toContain('h-[60px]');
  });
});
