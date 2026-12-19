/**
 * @file wizardPicture.test.tsx
 * @description The band at the top of the wizard card follows the step: the plot for the name and the setup code, then the stage of each later step, with the jars counted from the usable disks.
 */
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setBackupsClient, setDisksClient } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useWizardStore } from '@/stores/wizardStore';
import { SetupWizard } from './SetupWizard';

vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a> }));
vi.mock('@/pictures/firstrun', async (original) => ({
  ...(await original<typeof import('@/pictures/firstrun')>()),
  FirstRunPicture: ({ stage, disks }: { stage: string; disks: number }) => <div data-testid="first-run" data-stage={stage} data-disks={disks} />,
}));

const api = vi.hoisted(() => ({ getHealth: vi.fn(), getIdentity: vi.fn(), saveIdentity: vi.fn(), patchWizard: vi.fn(), getNetworkStatus: vi.fn(), getTailscale: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const todo = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } as const;
const disk = (id: string, system = false) => ({ id, name: id, model: id, sizeBytes: 1e12, hasData: false, fs: '', mountPoint: '', system, use: [], suggestedUse: [], freeBytes: 1e12 });

beforeEach(() => {
  sessionStorage.clear();
  vi.clearAllMocks();
  sessionStorage.clear();
  api.getHealth.mockResolvedValue({ status: 'ok', version: '0.3.0' });
  api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'UTC', timezones: ['UTC'] });
  api.saveIdentity.mockResolvedValue({ identity: {} });
  api.getNetworkStatus.mockResolvedValue({ proxyRunning: false, error: '', applied: '', yardHost: 'orchard.local', names: [], namesSetup: { state: '', error: '', job: '' }, acme: { directory: '', default: true, email: '' }, problems: {} });
  api.getTailscale.mockResolvedValue({ installed: false, state: 'NotInstalled', authURL: '', tailnet: '', name: '', https: false, certReady: false, devices: [] });
  api.patchWizard.mockImplementation(async (update: { steps?: Record<string, string>; finished?: boolean }) => ({ finished: update.finished ?? false, steps: { ...useWizardStore.getState().steps, ...update.steps } }));
  setDisksClient({ list: () => Promise.resolve([disk('sys', true), disk('a'), disk('b'), disk('c')]), apply: vi.fn(), setUse: vi.fn() });
  setBackupsClient({ recoveryKey: () => Promise.resolve(null), confirmRecoveryKey: () => Promise.resolve() });
  useWizardStore.setState({ loaded: true, finished: false, steps: { ...todo }, draft: null, error: null });
});

describe('the wizard picture', () => {
  it('shows the bare plot before the account, on the name and then the setup code', async () => {
    useAuthStore.setState({ phase: 'setup' });
    render(<SetupWizard />);
    expect(screen.getByTestId('first-run')).toHaveAttribute('data-stage', 'plot');
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    await screen.findByRole('heading', { name: /Prove it.s your server/ });
    expect(screen.getByTestId('first-run')).toHaveAttribute('data-stage', 'plot');
  });

  it('follows the steps after sign-in and counts the usable disks, not the system disk', async () => {
    useAuthStore.setState({ phase: 'ready' });
    useWizardStore.setState({ steps: { ...todo, name: 'done' } });
    render(<SetupWizard />);
    await screen.findByRole('heading', { name: 'Your disks' });
    expect(screen.getByTestId('first-run')).toHaveAttribute('data-stage', 'disks');
    await waitFor(() => expect(screen.getByTestId('first-run')).toHaveAttribute('data-disks', '3'));
    // Bring data in keeps the disks stage; the others each add to the yard.
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    await screen.findByRole('heading', { name: 'Bring in files from a disk' });
    expect(screen.getByTestId('first-run')).toHaveAttribute('data-stage', 'disks');
    fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(screen.getByTestId('first-run')).toHaveAttribute('data-stage', 'reach'));
    for (const next of ['backups', 'app']) {
      fireEvent.click(await screen.findByRole('button', { name: 'Skip for now' }));
      await waitFor(() => expect(screen.getByTestId('first-run')).toHaveAttribute('data-stage', next));
    }
  });
});
