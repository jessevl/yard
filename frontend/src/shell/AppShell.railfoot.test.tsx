/**
 * @file AppShell.railfoot.test.tsx
 * @description The foot of the rail is Frameer's RailFoot order: the app switcher (only when Yard lists a suite app that is installed), Terminal (the settings slot), then the account avatar last.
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

function renderShell() {
  globalThis.__media = () => false;
  useAuthStore.setState({ phase: 'starting', me: null, errorMessage: null });
  return render(<RouterProvider router={createAppRouter(createMemoryHistory({ initialEntries: ['/'] }))} />);
}

describe('rail foot', () => {
  beforeEach(() => {
    resetSuiteApps();
    api.getSuiteSwitcher.mockImplementation(() => Promise.resolve({ apps: [] }));
  });

  it('puts Terminal before the account, and the account last', async () => {
    renderShell();
    const rail = await screen.findByTestId('rail');
    const terminal = await within(rail).findByRole('link', { name: 'Terminal' });
    const account = within(rail).getByRole('button', { name: /^Account \(/ });
    expect(terminal.compareDocumentPosition(account)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    // The rail holds only its own controls (the docked pane is in AppFrame's card), so the account is its last.
    const all = Array.from(rail.querySelectorAll('a, button'));
    expect(all[all.length - 1]).toBe(account);
  }, 20_000);

  it('opens Frameer\'s account menu: name, theme, Your account, Sign out, and no Yard-as-provider rows', async () => {
    renderShell();
    const rail = await screen.findByTestId('rail');
    fireEvent.click(await within(rail).findByRole('button', { name: /^Account \(/ }));
    const menu = await screen.findByRole('dialog', { name: 'Account' });
    expect(within(menu).getByRole('radiogroup', { name: 'Theme' })).toBeInTheDocument();
    expect(within(menu).getByRole('button', { name: /Your account/ })).toBeInTheDocument();
    expect(within(menu).getByRole('button', { name: /Sign out/ })).toBeInTheDocument();
    expect(within(menu).queryByText(/Signed in with/)).toBeNull();
    expect(within(menu).queryByText(/Yard account/)).toBeNull();
  }, 20_000);

  it('signs out from the menu', async () => {
    const signOut = vi.fn(() => Promise.resolve());
    renderShell();
    const rail = await screen.findByTestId('rail');
    useAuthStore.setState({ signOut });
    fireEvent.click(await within(rail).findByRole('button', { name: /^Account \(/ }));
    fireEvent.click(within(await screen.findByRole('dialog', { name: 'Account' })).getByRole('button', { name: /Sign out/ }));
    expect(signOut).toHaveBeenCalled();
  }, 20_000);

  it('lists the installed suite apps in the switcher, above Terminal', async () => {
    api.getSuiteSwitcher.mockImplementation(() => Promise.resolve({ apps: [{ id: 'drift', name: 'Drift', url: 'https://drift.home' }] }));
    renderShell();
    const rail = await screen.findByTestId('rail');
    const button = await within(rail).findByRole('button', { name: 'Switch app' });
    const terminal = within(rail).getByRole('link', { name: 'Terminal' });
    expect(button.compareDocumentPosition(terminal)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    fireEvent.click(button);
    const menu = await screen.findByRole('menu', { name: 'Suite apps' });
    expect(within(menu).getByRole('menuitem', { name: /Drift/ })).toHaveAttribute('href', 'https://drift.home');
  }, 20_000);

  it('has no switcher while no suite app is installed', async () => {
    renderShell();
    const rail = await screen.findByTestId('rail');
    await within(rail).findByRole('link', { name: 'Terminal' });
    expect(api.getSuiteSwitcher).toHaveBeenCalled();
    expect(within(rail).queryByRole('button', { name: 'Switch app' })).toBeNull();
  }, 20_000);
});
