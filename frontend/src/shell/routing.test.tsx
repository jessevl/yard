/**
 * @file routing.test.tsx
 * @description What the app shows from the session, whatever the URL: setup while no admin exists, sign-in when signed out, the shell when signed in; a token that goes away (a 401) sends it back to sign-in. And the rail marks the current section with aria-current.
 */
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { RouterProvider, createMemoryHistory } from '@tanstack/react-router';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { pb } from '@/api';
import { createAppRouter } from '@/router';
import { useAuthStore } from '@/stores/authStore';
import { useWizardStore } from '@/stores/wizardStore';

const api = vi.hoisted(() => ({
  getSetupStatus: vi.fn(),
  isAuthenticated: vi.fn(),
  getMe: vi.fn(),
  getHealth: vi.fn(),
  getWizard: vi.fn(),
  // The Overview's reads and live topics answer quietly, so these tests stay about routing.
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
  listPrebuilt: vi.fn(() => new Promise(() => undefined)),
  listSuite: vi.fn(() => new Promise(() => undefined)),
  listDisks: vi.fn(() => new Promise(() => undefined)),
}));

vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function renderAt(path: string) {
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }));
  return render(<RouterProvider router={router} />);
}

beforeEach(() => {
  useAuthStore.setState({ phase: 'starting', me: null, errorMessage: null });
  api.getSetupStatus.mockResolvedValue({ needed: false });
  api.isAuthenticated.mockReturnValue(true);
  api.getMe.mockResolvedValue({ id: 'u1', linuxName: 'jelle', role: 'admin' });
  api.getHealth.mockResolvedValue({ status: 'ok', version: 'test' });
  api.getWizard.mockResolvedValue({ finished: true, steps: { name: 'done', disks: 'done', reach: 'done', backups: 'skipped', app: 'skipped' } });
  useWizardStore.setState({ loaded: false, finished: false });
});

describe('routing', () => {
  it('shows setup while no admin exists, whatever the path', async () => {
    api.getSetupStatus.mockResolvedValue({ needed: true });
    renderAt('/apps');
    // The wizard starts at the name; skipping it leads to the setup code.
    expect(await screen.findByRole('heading', { name: 'Name this server' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    expect(await screen.findByLabelText('Setup code')).toBeInTheDocument();
    expect(screen.queryByTestId('rail')).not.toBeInTheDocument();
    // The first test also pays for loading the lazy route modules, which takes over 5 s on a busy machine.
  }, 20_000);

  it('shows the first-run wizard after sign-in until it is finished', async () => {
    api.getWizard.mockResolvedValue({ finished: false, steps: { name: 'done', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } });
    renderAt('/apps');
    expect(await screen.findByRole('heading', { name: 'Your disks' })).toBeInTheDocument();
    expect(screen.queryByTestId('rail')).not.toBeInTheDocument();
  });

  it('shows sign-in without a token', async () => {
    api.isAuthenticated.mockReturnValue(false);
    renderAt('/');
    expect(await screen.findByRole('heading', { name: 'Welcome back' })).toBeInTheDocument();
    expect(api.getMe).not.toHaveBeenCalled();
  });

  it('shows sign-in when the server rejects the token', async () => {
    api.getMe.mockRejectedValue(new ClientResponseError({ status: 401, response: { message: 'The request requires valid record authorization token.' } }));
    renderAt('/');
    expect(await screen.findByRole('heading', { name: 'Welcome back' })).toBeInTheDocument();
  });

  it('shows the shell when signed in, and sign-in once the token goes away (a 401 clears it)', async () => {
    pb.authStore.save('token', null);
    renderAt('/');
    expect(await screen.findByTestId('rail')).toBeInTheDocument();
    expect(screen.getByTestId('overview')).toBeInTheDocument();
    act(() => pb.authStore.clear());
    expect(await screen.findByRole('heading', { name: 'Welcome back' })).toBeInTheDocument();
  });

  it('renders the Host route as Updates', async () => {
    renderAt('/host');
    expect(await screen.findByTestId('host-updates-page')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Updates' })).toBeInTheDocument();
  });
});

describe('the old suite address', () => {
  it('redirects /apps/suite to the Pre-built apps page', async () => {
    renderAt('/apps/suite');
    expect(await screen.findByTestId('prebuilt-page')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Pre-built apps' })).toBeInTheDocument();
  });
});

describe('rail', () => {
  it('marks the current section, and only that one, with aria-current', async () => {
    renderAt('/storage');
    const rail = await screen.findByTestId('rail');
    const sections = within(rail).getByRole('navigation', { name: 'Sections' });
    expect(within(sections).getByRole('link', { name: 'Storage' })).toHaveAttribute('aria-current', 'page');
    const others = within(sections)
      .getAllByRole('link')
      .filter((link) => link.getAttribute('aria-label') !== 'Storage');
    expect(others).toHaveLength(6);
    others.forEach((link) => expect(link).not.toHaveAttribute('aria-current'));
  });

  it('keeps Overview current on its pane pages', async () => {
    renderAt('/alerts');
    const rail = await screen.findByTestId('rail');
    expect(within(rail).getByRole('link', { name: 'Overview' })).toHaveAttribute('aria-current', 'page');
    const pane = screen.getByTestId('pane');
    expect(within(pane).getByRole('link', { name: 'Alerts' })).toHaveAttribute('aria-current', 'page');
  });
});
