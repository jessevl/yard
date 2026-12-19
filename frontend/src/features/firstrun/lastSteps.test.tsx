/**
 * @file lastSteps.test.tsx
 * @description Reaching Yard, Host's "Set up Yard" page: the proxy is not started before the person presses something, Continue starts it when nothing was set up, and the page lists what was done and skipped and reopens the wizard.
 */
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useAuthStore } from '@/stores/authStore';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useWizardStore } from '@/stores/wizardStore';
import { HostSetupPage } from './HostSetupPage';
import { ReachStep } from './ReachStep';

vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a> }));
vi.mock('@frameer/shell/useShellMode', () => ({ useIsMobile: () => false }));

const api = vi.hoisted(() => ({
  getNetworkStatus: vi.fn(),
  getHomeDomain: vi.fn(),
  listHomeProviders: vi.fn(),
  listRoutes: vi.fn(),
  applyNetwork: vi.fn(),
  getTailscale: vi.fn(),
  patchWizard: vi.fn(),
  getWizard: vi.fn(),
  getJob: vi.fn(),
}));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));
vi.mock('@/lib/useJob', () => ({ useJob: () => ({ job: undefined, lines: [] }), stripStamp: (s: string) => s }));

const todo = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } as const;
const net = (extra = {}) => ({ proxyRunning: false, error: '', applied: '', yardHost: 'orchard.local', names: [], namesSetup: { state: '', error: '', job: '' }, acme: { directory: '', default: true, email: '' }, problems: {}, ...extra });

beforeEach(() => {
  vi.clearAllMocks();
  useWizardStore.setState({ loaded: true, finished: false, steps: { ...todo }, draft: null, error: null });
  api.patchWizard.mockImplementation(async (update: { steps?: Record<string, string>; finished?: boolean }) => ({ finished: update.finished ?? false, steps: { ...todo, ...update.steps } }));
  api.getWizard.mockResolvedValue({ finished: true, steps: { ...todo, name: 'done', disks: 'skipped' } });
  useAuthStore.setState({ me: { id: 'u1', owner: true } as never });
  useHomeDomainStore.setState({ status: null, providers: null, error: null, warning: null });
  api.getHomeDomain.mockResolvedValue({ configured: false, domain: '', provider: '', providerLabel: '', credentialsSet: false, apps: [], appsPending: [], hideHomeHttp: false, hideCATrust: false, error: '' });
  api.listHomeProviders.mockResolvedValue([]);
  api.listRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
  api.getTailscale.mockResolvedValue({ installed: false, state: 'NotInstalled', authURL: '', tailnet: '', name: '', https: false, certReady: false, devices: [] });
});

describe('ReachStep', () => {
  it('shows the name and starts the proxy only when asked', async () => {
    api.getNetworkStatus.mockResolvedValue(net());
    api.applyNetwork.mockResolvedValue(undefined);
    render(<ReachStep onDone={() => undefined} onSkip={() => undefined} />);
    expect((await screen.findAllByText('orchard.local')).length).toBeGreaterThan(0);
    expect(api.applyNetwork).not.toHaveBeenCalled();
    // The domain is the recommended way; until one is turned on, Yard uses local names and keeps the trust steps.
    expect(await screen.findByRole('region', { name: 'Recommended' })).toBeInTheDocument();
    expect(screen.getByText(/Until a domain is turned on, Yard uses local names/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Download the certificate' })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Set up local name' }));
    await waitFor(() => expect(api.applyNetwork).toHaveBeenCalledTimes(1));
  });

  it('hides the trust steps for local names while a home domain is set', async () => {
    api.getNetworkStatus.mockResolvedValue(net({ hideCATrust: true, hideHomeHttp: true, homeDomain: 'home.example.com' }));
    render(<ReachStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByRole('button', { name: 'Set up local name' });
    expect(screen.queryByRole('button', { name: 'Download the certificate' })).toBeNull();
    expect(screen.queryByText('Trust Yard on your devices')).toBeNull();
  });

  it('opens the same three-question sheet as the Network page', async () => {
    api.getNetworkStatus.mockResolvedValue(net());
    render(<ReachStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Use my domain' }));
    expect(await screen.findByRole('dialog', { name: 'Use my domain' })).toBeInTheDocument();
    expect(screen.getByLabelText('Your domain')).toBeInTheDocument();
  });

  it('offers Tailscale as optional and marks the step done on Continue', async () => {
    api.getNetworkStatus.mockResolvedValue(net({ proxyRunning: true, namesSetup: { state: 'ready', error: '', job: '' } }));
    const onDone = vi.fn();
    render(<ReachStep onDone={onDone} onSkip={() => undefined} />);
    expect(await screen.findByRole('button', { name: 'Install Tailscale' })).toBeInTheDocument();
    expect(await screen.findByText('Ready')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { reach: 'done' } });
    expect(api.applyNetwork).not.toHaveBeenCalled();
  });

  it('starts the local name on Continue when nothing was set up, and stays when that fails', async () => {
    api.getNetworkStatus.mockResolvedValue(net());
    api.applyNetwork.mockRejectedValueOnce(new Error('boom')).mockResolvedValue(undefined);
    const onDone = vi.fn();
    render(<ReachStep onDone={onDone} onSkip={() => undefined} />);
    await screen.findAllByText('orchard.local');
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(await screen.findByText('Yard could not start the proxy.')).toBeInTheDocument();
    expect(onDone).not.toHaveBeenCalled();
    expect(api.patchWizard).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(api.applyNetwork).toHaveBeenCalledTimes(2);
  });
});
describe('HostSetupPage', () => {
  it('lists what was done and skipped, and opens the wizard again', async () => {
    render(<HostSetupPage />);
    await waitFor(() => expect(screen.getAllByText('Done').length).toBeGreaterThan(0));
    expect(screen.getByText('Skipped')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Open the setup guide' }));
    await waitFor(() => expect(api.patchWizard).toHaveBeenCalledWith({ finished: false }));
    expect(useWizardStore.getState().finished).toBe(false);
  });
});
