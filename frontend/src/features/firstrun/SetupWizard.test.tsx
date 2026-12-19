/**
 * @file SetupWizard.test.tsx
 * @description The wizard frame: before the account it walks name then setup code; after sign-in it applies the draft and resumes at the first step still to do; skipping a step records it and moves on; skipping the whole setup finishes it.
 */
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setBackupsClient, setDisksClient } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useWizardStore } from '@/stores/wizardStore';
import { SetupWizard } from './SetupWizard';

vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a> }));

const api = vi.hoisted(() => ({ getHealth: vi.fn(), getIdentity: vi.fn(), saveIdentity: vi.fn(), patchWizard: vi.fn(), getNetworkStatus: vi.fn(), getTailscale: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const todo = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } as const;

beforeEach(() => {
  sessionStorage.clear();
  vi.clearAllMocks();
  sessionStorage.clear();
  api.getHealth.mockResolvedValue({ status: 'ok', version: '0.3.0' });
  api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'UTC', timezones: ['UTC'] });
  api.saveIdentity.mockResolvedValue({ identity: {} });
  api.getNetworkStatus.mockResolvedValue({ proxyRunning: false, error: '', applied: '', yardHost: 'orchard.local', names: [], namesSetup: { state: '', error: '', job: '' }, acme: { directory: '', default: true, email: '' }, problems: {} });
  api.getTailscale.mockResolvedValue({ installed: false, state: 'NotInstalled', authURL: '', tailnet: '', name: '', https: false, certReady: false, devices: [] });
  api.patchWizard.mockImplementation(async (update: { steps?: Record<string, string>; finished?: boolean }) => {
    const steps = { ...useWizardStore.getState().steps, ...update.steps };
    return { finished: update.finished ?? useWizardStore.getState().finished, steps };
  });
  setDisksClient({ list: () => Promise.resolve(null), apply: vi.fn(), setUse: vi.fn() });
  setBackupsClient({ recoveryKey: () => Promise.resolve(null), confirmRecoveryKey: () => Promise.resolve() });
  useWizardStore.setState({ loaded: true, finished: false, steps: { ...todo }, draft: null, error: null });
});

describe('before the account exists', () => {
  beforeEach(() => useAuthStore.setState({ phase: 'setup' }));

  it('starts at the name, then asks for the setup code', async () => {
    render(<SetupWizard />);
    expect(screen.getByRole('heading', { name: 'Name this server' })).toBeInTheDocument();
    expect(screen.getByRole('navigation', { name: 'Setup steps' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    expect(await screen.findByRole('heading', { name: 'Prove it’s your server' })).toBeInTheDocument();
    // Nothing reaches the host or the server's progress before the account exists.
    expect(api.saveIdentity).not.toHaveBeenCalled();
    expect(api.patchWizard).not.toHaveBeenCalled();
  });

  it('lists all seven steps and none can be opened yet', () => {
    render(<SetupWizard />);
    const nav = screen.getByRole('navigation', { name: 'Setup steps' });
    expect(nav.querySelectorAll('li')).toHaveLength(8);
    expect(nav.querySelectorAll('button')).toHaveLength(0);
  });

  it('has a compact "Step 1 of 8" header with a progress bar for the phone', () => {
    render(<SetupWizard />);
    const compact = screen.getByTestId('wizard-compact');
    expect(compact).toHaveTextContent(/Step 1 of 8 · Name/);
    expect(screen.getByRole('progressbar', { name: 'Setup progress' })).toHaveAttribute('aria-valuenow', '1');
  });
});

describe('after sign-in', () => {
  beforeEach(() => useAuthStore.setState({ phase: 'ready' }));

  it('applies the draft and resumes at the first step still to do', async () => {
    useWizardStore.getState().setDraft({ prettyName: 'Pear', hostname: 'pear', timezone: 'UTC' });
    render(<SetupWizard />);
    expect(await screen.findByRole('heading', { name: 'Your disks' })).toBeInTheDocument();
    expect(api.saveIdentity).toHaveBeenCalledWith({ prettyName: 'Pear', hostname: 'pear', timezone: 'UTC' });
  });

  it('returns to the name with the host error when the draft is refused', async () => {
    api.saveIdentity.mockRejectedValue(new Error('refused'));
    useWizardStore.getState().setDraft({ prettyName: 'Pear', hostname: 'pear', timezone: 'Mars/Olympus' });
    render(<SetupWizard />);
    expect(await screen.findByRole('heading', { name: 'Name this server' })).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('Yard could not set the name and time zone.');
    expect(screen.getByLabelText('Name')).toHaveValue('Pear');
  });

  it('resumes after a reload where the server says the person stopped', async () => {
    useWizardStore.setState({ steps: { ...todo, name: 'done', disks: 'skipped', bring: 'skipped', reach: 'done' } });
    render(<SetupWizard />);
    expect(await screen.findByRole('heading', { name: 'Backups' })).toBeInTheDocument();
  });

  it('records a skipped step and moves to the next', async () => {
    useWizardStore.setState({ steps: { ...todo, name: 'done' } });
    render(<SetupWizard />);
    await screen.findByRole('heading', { name: 'Your disks' });
    await screen.findByTestId('disks-unavailable');
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    // Bring data in follows Disks; a box with no disk to bring in lets the person carry on.
    expect(await screen.findByRole('heading', { name: 'Bring in files from a disk' })).toBeInTheDocument();
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { disks: 'skipped' } });
    fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
    expect(await screen.findByRole('heading', { name: 'Reaching Yard' })).toBeInTheDocument();
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { bring: 'skipped' } });
  });

  it('lets any step be opened from the list and shows skipped ones as such', async () => {
    useWizardStore.setState({ steps: { ...todo, name: 'done', disks: 'skipped', bring: 'todo' } });
    render(<SetupWizard />);
    await screen.findByRole('heading', { name: 'Bring in files from a disk' });
    expect(screen.getByText('Skipped. You can do it later.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Disks/ }));
    expect(await screen.findByRole('heading', { name: 'Your disks' })).toBeInTheDocument();
  });

  it('goes back to the step before with Back , and the first step has none', async () => {
    useWizardStore.setState({ steps: { ...todo, name: 'done', disks: 'done', bring: 'done' } });
    render(<SetupWizard />);
    await screen.findByRole('heading', { name: 'Reaching Yard' });
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByRole('heading', { name: 'Bring in files from a disk' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByRole('heading', { name: 'Your disks' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByRole('heading', { name: 'Name this server' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Back' })).toBeNull();
  });

  it('finishes for good with Skip setup', async () => {
    useWizardStore.setState({ steps: { ...todo, name: 'done' } });
    render(<SetupWizard />);
    await screen.findByRole('heading', { name: 'Your disks' });
    fireEvent.click(screen.getByRole('button', { name: 'Skip setup' }));
    await waitFor(() => expect(useWizardStore.getState().finished).toBe(true));
    expect(api.patchWizard).toHaveBeenCalledWith({ finished: true });
  });
});

describe('the footer ', () => {
  it('shows only Yard’s version before sign-in, even if the server sent more', async () => {
    useAuthStore.setState({ phase: 'setup' });
    api.getHealth.mockResolvedValue({ status: 'ok', version: '0.3.0', docker: '28.4.0', os: 'Ubuntu 24.04.3 LTS' });
    render(<SetupWizard />);
    expect(await screen.findByTestId('wizard-footer')).toHaveTextContent(/^Yard 0\.3\.0$/);
  });

  it('adds the Docker and OS versions after sign-in', async () => {
    useAuthStore.setState({ phase: 'ready' });
    api.getHealth.mockResolvedValue({ status: 'ok', version: '0.3.0', docker: '28.4.0', os: 'Ubuntu 24.04.3 LTS' });
    render(<SetupWizard />);
    expect(await screen.findByTestId('wizard-footer')).toHaveTextContent('Yard 0.3.0 · running as the yard container on Docker 28.4.0, Ubuntu 24.04.3 LTS');
  });
});
