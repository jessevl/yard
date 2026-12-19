/**
 * @file AppShell.phoneapps.test.tsx
 * @description On a phone (no rail) the More sheet ends with the suite apps list, only when Yard lists another installed suite app.
 */
import { fireEvent, render, screen, within } from '@testing-library/react';
import { RouterProvider, createMemoryHistory } from '@tanstack/react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createAppRouter } from '@/router';
import { resetSuiteApps } from '@frameer/shell/suiteApps';
import { useAuthStore } from '@/stores/authStore';

const api = vi.hoisted(() => ({
  isAuthenticated: vi.fn(() => true),
  getSetupStatus: vi.fn(() => Promise.resolve({ needed: false })),
  getMe: vi.fn(() => Promise.resolve({ id: 'u1', linuxName: 'jelle', role: 'admin' })),
  getHealth: vi.fn(() => Promise.resolve({ status: 'ok', version: 'test' })),
  getWizard: vi.fn(() => Promise.resolve({ finished: true, steps: { name: 'done', disks: 'done', reach: 'done', backups: 'skipped', app: 'skipped' } })),
  getHostSummary: vi.fn(() => new Promise(() => undefined)),
  getHostCurrent: vi.fn(() => new Promise(() => undefined)),
  getHostHistory: vi.fn(() => new Promise(() => undefined)),
  getStorageSummary: vi.fn(() => new Promise(() => undefined)),
  listApps: vi.fn(() => new Promise(() => undefined)),
  getAttention: vi.fn(() => Promise.resolve([])),
  listAlerts: vi.fn(() => Promise.resolve([])),
  listActivity: vi.fn(() => Promise.resolve({ items: [], next: '' })),
  getDockerDF: vi.fn(() => new Promise(() => undefined)),
  getDockerPage: vi.fn(() => new Promise(() => undefined)),
  getHostUpdates: vi.fn(() => new Promise(() => undefined)),
  getSuiteSwitcher: vi.fn((): Promise<unknown> => Promise.resolve({ apps: [] })),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function renderPhone() {
  globalThis.__media = (q) => q.includes('max-width');
  useAuthStore.setState({ phase: 'starting', me: null, errorMessage: null });
  return render(<RouterProvider router={createAppRouter(createMemoryHistory({ initialEntries: ['/'] }))} />);
}

describe('phone suite apps list', () => {
  beforeEach(() => {
    resetSuiteApps();
    api.getSuiteSwitcher.mockImplementation(() => Promise.resolve({ apps: [] }));
  });

  it('ends the More sheet with the other suite apps', async () => {
    api.getSuiteSwitcher.mockImplementation(() => Promise.resolve({ apps: [{ id: 'drift', name: 'Drift', url: 'https://drift.home' }] }));
    renderPhone();
    fireEvent.click(await screen.findByRole('button', { name: 'More' }));
    const list = await screen.findByTestId('suite-apps-list');
    expect(within(list).getByRole('link', { name: /Drift/ })).toHaveAttribute('href', 'https://drift.home');
  }, 20_000);

  it('shows no list without another suite app', async () => {
    renderPhone();
    fireEvent.click(await screen.findByRole('button', { name: 'More' }));
    await screen.findByRole('button', { name: 'Sign out' });
    expect(api.getSuiteSwitcher).toHaveBeenCalled();
    expect(screen.queryByTestId('suite-apps-list')).toBeNull();
  }, 20_000);
});
