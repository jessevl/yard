/**
 * @file AppShell.moments.test.tsx
 * @description The shell's moments: a page that throws shows the container off its bay with Frameer's words instead of a blank stage, and `?` opens the shortcuts sheet while `g` `a` goes to Apps, but not while typing.
 * Used by: the test run.
 */
import { act, fireEvent, render, screen } from '@testing-library/react';
import { RouterProvider, createMemoryHistory } from '@tanstack/react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createAppRouter } from '@/router';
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
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const page = vi.hoisted(() => ({ throws: false }));
vi.mock('@/features/overview/OverviewPage', () => ({
  OverviewPage: () => {
    if (page.throws) throw new Error('the page broke');
    return <p>Overview page</p>;
  },
}));

function renderShell(path = '/') {
  useAuthStore.setState({ phase: 'starting', me: null, errorMessage: null });
  return render(<RouterProvider router={createAppRouter(createMemoryHistory({ initialEntries: [path] }))} />);
}

beforeEach(() => {
  page.throws = false;
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});
afterEach(() => {
  vi.restoreAllMocks();
  globalThis.__media = () => false;
});

describe('the stage', () => {
  it('shows the container off its bay when a page throws', async () => {
    page.throws = true;
    renderShell();
    expect(await screen.findByRole('heading', { name: 'Something went wrong' }, { timeout: 10_000 })).toBeInTheDocument();
    const stage = document.getElementById('main');
    expect(stage?.querySelector('[aria-hidden="true"].h-\\[120px\\].w-\\[168px\\]')).not.toBeNull();
    expect(screen.getByRole('button', { name: /Try Again/ })).toBeInTheDocument();
  }, 20_000);
});

describe('shortcuts in the shell', () => {
  it('? opens the sheet, and g then a goes to Apps', async () => {
    renderShell();
    await screen.findByText('Overview page', {}, { timeout: 10_000 });
    fireEvent.keyDown(window, { key: '?', shiftKey: true });
    expect(await screen.findByText('Go to Overview')).toBeInTheDocument();
    fireEvent.keyDown(window, { key: 'g' });
    fireEvent.keyDown(window, { key: 'a' });
    await act(async () => {});
    await vi.waitFor(() => expect(screen.queryByText('Overview page')).toBeNull(), { timeout: 10_000 });
    expect(screen.queryByText('Go to Overview')).toBeNull();
  }, 30_000);

  it('does nothing when the keys are typed in a field', async () => {
    renderShell();
    await screen.findByText('Overview page', {}, { timeout: 10_000 });
    const input = document.createElement('input');
    document.body.appendChild(input);
    fireEvent.keyDown(input, { key: '?' });
    expect(screen.queryByText('Go to Overview')).toBeNull();
    input.remove();
  }, 20_000);
});
