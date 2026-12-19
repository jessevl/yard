/**
 * @file AppStep.test.tsx
 * @description The apps step ("Which apps do you want?"): the three suite apps with a line each, an install that needs the answers and goes one app after the other, the one-time link after it, skipping, and an app that did not start: Try again, with the private-images sign-in open beside it.
 */
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { SuiteApp } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useSuiteStore } from '@/stores/suiteStore';
import { useWizardStore } from '@/stores/wizardStore';
import { AppStep } from './AppStep';

vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a> }));
vi.mock('@frameer/shell/useShellMode', () => ({ useIsMobile: () => false }));

const api = vi.hoisted(() => ({
  listSuite: vi.fn(),
  installSuiteApp: vi.fn(),
  getClaimLink: vi.fn(),
  getIdentity: vi.fn(),
  listAppRoutes: vi.fn(),
  patchWizard: vi.fn(),
  listRegistries: vi.fn(),
  listDisks: vi.fn(),
}));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const todo = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } as const;

const app = (id: SuiteApp['id'], name: string, extra: Partial<SuiteApp> = {}): SuiteApp => ({
  id,
  name,
  summary: `${name} does things.`,
  version: '1.0.0',
  image: `ghcr.io/jessevl/${id}:1.0.0`,
  port: 8000,
  installed: false,
  state: '',
  claim: 'none',
  dbAdminAvailable: false,
  dbAdmin: false,
  ...extra,
});

const fresh = () => [app('harbour', 'Harbour'), app('drift', 'Drift'), app('lighthouse', 'Lighthouse')];

beforeEach(() => {
  vi.clearAllMocks();
  useSuiteStore.getState().reset();
  useWizardStore.setState({ loaded: true, finished: false, steps: { ...todo }, draft: null, filesDisk: null, error: null });
  api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'Europe/Amsterdam', timezones: [] });
  useAuthStore.setState({ me: null });
  api.listAppRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: ['harbour', 'drift', 'lighthouse'].map((id) => ({ id, app: id, host: `${id}.local` })) });
  api.getClaimLink.mockResolvedValue(null);
  api.listRegistries.mockResolvedValue([]);
  api.listDisks.mockResolvedValue({ disks: [] });
  api.patchWizard.mockImplementation(async (update: { steps?: Record<string, string> }) => ({ finished: false, steps: { ...todo, ...update.steps } }));
});

describe('AppStep', () => {
  const place = (serial: string, name: string) => ({ serial, name, model: name === 'data3' ? 'TOSHIBA HDWG480' : 'WDC WD80EFZZ', size: 8001563222016, role: 'data', use: ['files'], attached: true, mounted: true, ejected: false, mount: `/mnt/${name}` });

  it('starts from the disk chosen for Files in the disks step, not the one with the most room', async () => {
    api.listDisks.mockResolvedValue({ disks: [place('WD-1', 'data1'), place('X1', 'data3')] });
    api.listSuite.mockResolvedValue([app('harbour', 'Harbour', { placement: { state: { serial: 'SYS', name: 'system' }, files: { serial: 'WD-1', name: 'data1' }, filesInState: false } })]);
    useWizardStore.setState({ filesDisk: 'X1' });
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    expect(await screen.findByText(/Files on the 8 TB Toshiba disk/)).toBeInTheDocument();
    expect(screen.queryByText(/8 TB WD/)).not.toBeInTheDocument();
    await waitFor(() => expect(useSuiteStore.getState().files.filesDisk).toBe('X1'));
  });

  it('says why another disk is used when the chosen one is not ready', async () => {
    api.listDisks.mockResolvedValue({ disks: [place('WD-1', 'data1'), { ...place('X1', 'data3'), mounted: false }] });
    api.listSuite.mockResolvedValue([app('harbour', 'Harbour', { placement: { state: { serial: 'SYS', name: 'system' }, files: { serial: 'WD-1', name: 'data1' }, filesInState: false } })]);
    useWizardStore.setState({ filesDisk: 'X1' });
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    expect(await screen.findByText(/You chose 8 TB Toshiba for Files, but it is not ready yet/)).toBeInTheDocument();
  });

  it('offers Harbour, Drift and Lighthouse with a line each', async () => {
    api.listSuite.mockResolvedValue(fresh());
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    expect(await screen.findByRole('heading', { name: 'Which apps do you want?' })).toBeInTheDocument();
    for (const name of ['Harbour', 'Drift', 'Lighthouse']) {
      expect(screen.getByRole('checkbox', { name })).not.toBeChecked();
      expect(screen.getByText(`${name} does things.`)).toBeInTheDocument();
    }
    // Nothing chosen: nothing to install, and the answers are not asked yet.
    expect(screen.getByRole('button', { name: 'Install' })).toBeDisabled();
    expect(screen.queryByLabelText('Your e-mail')).not.toBeInTheDocument();
  });

  it('gives each app its own icon, aria-hidden, beside, not inside, the checkbox label', async () => {
    api.listSuite.mockResolvedValue(fresh());
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByRole('heading', { name: 'Which apps do you want?' });
    for (const id of ['harbour', 'drift', 'lighthouse']) {
      const pic = screen.getByTestId(`suite-icon-${id}`);
      expect(pic).toHaveAttribute('aria-hidden', 'true');
      expect(pic.closest('label')).toBeNull();
    }
  });

  it('asks for the answers, installs the chosen apps one after the other and shows each link', async () => {
    let installed = new Set<string>();
    api.listSuite.mockImplementation(async () => fresh().map((a) => (installed.has(a.id) ? { ...a, installed: true, state: 'deployed', claim: 'ready' as const } : a)));
    api.installSuiteApp.mockImplementation(async (id: string) => {
      installed = new Set([...installed, id]);
      return { app: { slug: id }, jobs: { deploy: 'd', claim: 'c' } };
    });
    api.getClaimLink.mockImplementation(async (id: string) => ({ url: `https://${id}.local/claim/abc`, expiresAt: new Date(Date.now() + 3_600_000).toISOString() }));
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Harbour' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Lighthouse' }));
    expect(screen.getByRole('button', { name: 'Install 2 apps' })).toBeEnabled();
    // The household name starts from the server's name.
    await waitFor(() => expect(screen.getByLabelText('Household name')).toHaveValue('Orchard'));

    fireEvent.click(screen.getByRole('button', { name: 'Install 2 apps' }));
    expect(await screen.findByText('Give the admin a name.')).toBeInTheDocument();
    expect(api.installSuiteApp).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('Your name'), { target: { value: 'Jelle' } });
    fireEvent.change(screen.getByLabelText('Your e-mail'), { target: { value: 'jelle@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Install 2 apps' }));

    const link = await screen.findByRole('link', { name: /Open Harbour to finish its setup/ });
    expect(link).toHaveAttribute('href', 'https://harbour.local/claim/abc');
    expect(screen.getByRole('link', { name: /Open Lighthouse to finish its setup/ })).toBeInTheDocument();
    expect(api.installSuiteApp.mock.calls.map((c) => c[0])).toEqual(['harbour', 'lighthouse']);
    expect(api.installSuiteApp.mock.calls[0]?.[1]).toEqual({ household: { name: 'Orchard', timeZone: 'Europe/Amsterdam' }, admin: { name: 'Jelle', email: 'jelle@example.com' } });
  });

  it('marks the step done on Finish', async () => {
    api.listSuite.mockResolvedValue([app('harbour', 'Harbour', { installed: true, state: 'deployed' }), app('drift', 'Drift', { installed: true, state: 'deployed' }), app('lighthouse', 'Lighthouse', { installed: true, state: 'deployed' })]);
    const onDone = vi.fn();
    render(<AppStep onDone={onDone} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Finish' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { app: 'done' } });
  });

  it('shows an install that failed and keeps the choice', async () => {
    api.listSuite.mockResolvedValue(fresh());
    api.installSuiteApp.mockRejectedValue(new ClientResponseError({ status: 500 }));
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Drift' }));
    fireEvent.change(screen.getByLabelText('Your name'), { target: { value: 'Jelle' } });
    fireEvent.change(screen.getByLabelText('Your e-mail'), { target: { value: 'jelle@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Install Drift' }));
    expect(await screen.findByText('Yard could not install that.')).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: 'Drift' })).toBeChecked();
  });

  it('installs the other apps when one fails, and offers that one again beside their links', async () => {
    const installed = new Set<string>();
    api.listSuite.mockImplementation(async () => fresh().map((a) => (installed.has(a.id) ? { ...a, installed: true, state: 'deployed', claim: 'ready' as const } : a)));
    api.installSuiteApp.mockImplementation(async (id: string) => {
      if (id === 'harbour' && !installed.has('drift')) throw new ClientResponseError({ status: 500 });
      installed.add(id);
      return { app: { slug: id }, jobs: { deploy: 'd', claim: 'c' } };
    });
    api.getClaimLink.mockImplementation(async (id: string) => ({ url: `https://${id}.local/claim/abc`, expiresAt: new Date(Date.now() + 3_600_000).toISOString() }));
    useAuthStore.setState({ me: { id: 'u', linuxName: 'jelle', name: 'jelle', email: 'jelle@example.com', role: 'admin', owner: true } });
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Harbour' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Drift' }));
    await waitFor(() => expect(screen.getByLabelText('Household name')).toHaveValue('Orchard'));
    fireEvent.click(screen.getByRole('button', { name: 'Install 2 apps' }));
    expect(await screen.findByRole('link', { name: /Open Drift to finish its setup/ })).toBeInTheDocument();
    expect(screen.getByText('Yard could not install that.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again to install Harbour' }));
    expect(await screen.findByRole('link', { name: /Open Harbour to finish its setup/ })).toBeInTheDocument();
    expect(screen.queryByText('Yard could not install that.')).not.toBeInTheDocument();
  });

  it('does not ask for the name and e-mail the Yard account already has', async () => {
    api.listSuite.mockResolvedValue(fresh());
    api.installSuiteApp.mockResolvedValue({ app: { slug: 'drift' }, jobs: { deploy: 'd', claim: 'c' } });
    useAuthStore.setState({ me: { id: 'u', linuxName: 'jelle', name: 'jelle', email: 'jelle@example.com', role: 'admin', owner: true } });
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Drift' }));
    expect(screen.queryByLabelText('Your e-mail')).not.toBeInTheDocument();
    expect(screen.getByText(/You become the admin of each app/)).toHaveTextContent('jelle@example.com');
    await waitFor(() => expect(screen.getByLabelText('Household name')).toHaveValue('Orchard'));
    fireEvent.click(screen.getByRole('button', { name: 'Install Drift' }));
    await waitFor(() => expect(api.installSuiteApp.mock.calls[0]?.[1]).toEqual({ household: { name: 'Orchard', timeZone: 'Europe/Amsterdam' }, admin: { name: 'Jelle', email: 'jelle@example.com' } }));
  });

  it('never links to an app that has no address: its usual name may be another server', async () => {
    api.listAppRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
    api.listSuite.mockResolvedValue([app('drift', 'Drift', { installed: true, state: 'deployed', claim: 'ready' })]);
    api.getClaimLink.mockResolvedValue({ url: 'https://drift.local/claim/abc', expiresAt: new Date(Date.now() + 3_600_000).toISOString() });
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    expect(await screen.findByText(/Drift runs, but it has no address yet/)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Open Drift/ })).not.toBeInTheDocument();
  });

  it('can be skipped', async () => {
    api.listSuite.mockResolvedValue(fresh());
    const onSkip = vi.fn();
    render(<AppStep onDone={() => undefined} onSkip={onSkip} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Skip for now' }));
    expect(onSkip).toHaveBeenCalled();
  });

  it('offers Try again for an app that did not start, with the sign-in for private images open', async () => {
    api.listSuite.mockResolvedValueOnce([app('harbour', 'Harbour', { installed: true, state: 'failed', claim: 'failed' })]).mockResolvedValue([app('harbour', 'Harbour', { installed: true, state: 'deploying', claim: 'pending' })]);
    api.installSuiteApp.mockResolvedValue({ jobs: { deploy: 'd', claim: 'c' }, retried: true });
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    expect(await screen.findByText(/Harbour did not start/)).toBeInTheDocument();
    expect(screen.getByText('Private images').closest('details')).toHaveAttribute('open');
    // The wizard has no Apps page yet: no link to one.
    expect(screen.queryByRole('link', { name: 'See what went wrong' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(api.installSuiteApp).toHaveBeenCalledWith('harbour', expect.anything(), {}));
    expect(await screen.findByText('Installing Harbour…')).toBeInTheDocument();
  });
});

describe('AppStep placement', () => {
  it('says where each app will live, with the one-disk sentence when the files sit with the databases', async () => {
    api.listSuite.mockResolvedValue([app('harbour', 'Harbour', { placement: { state: { serial: 'S1', name: 'system' }, files: null } }), app('drift', 'Drift', { placement: { state: { serial: 'S1', name: 'system' }, files: { serial: 'S2', name: 'data1' } } }), app('lighthouse', 'Lighthouse')]);
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByRole('checkbox', { name: 'Harbour' });
    expect(screen.getByText('All on the system disk. Add a disk for files later and Yard can move them.')).toBeInTheDocument();
    expect(screen.getByText('App data on the system disk · Files on the data1 disk')).toBeInTheDocument();
  });

  it('offers Change for the files disk once an app is ticked, and sends the choice', async () => {
    api.listSuite.mockResolvedValue(fresh().map((a) => ({ ...a, placement: { state: { serial: 'S1', name: 'system' }, files: { serial: 'S2', name: 'data1' } } })));
    api.listDisks.mockResolvedValue({ disks: [{ serial: 'S1', name: 'system', role: 'system', use: ['apps'], attached: true, mounted: true, ejected: false }, { serial: 'S2', name: 'data1', role: 'data', use: ['files'], attached: true, mounted: true, ejected: false }] });
    api.installSuiteApp.mockResolvedValue({ app: { slug: 'drift' }, jobs: { deploy: 'd', claim: 'c' } });
    render(<AppStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Drift' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Change' }));
    fireEvent.click(screen.getByRole('radio', { name: 'Keep files with the databases' }));
    fireEvent.change(screen.getByLabelText('Your name'), { target: { value: 'Jelle' } });
    fireEvent.change(screen.getByLabelText('Your e-mail'), { target: { value: 'jelle@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Install Drift' }));
    await waitFor(() => expect(api.installSuiteApp).toHaveBeenCalled());
    expect(api.installSuiteApp.mock.calls[0]?.[2]).toEqual({ keepFilesWithState: true });
  });
});
