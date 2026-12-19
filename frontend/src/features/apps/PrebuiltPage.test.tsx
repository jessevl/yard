/**
 * @file PrebuiltPage.test.tsx
 * @description The Pre-built apps page: the Yard apps group with a state, a placement line and Open or Install per row; the Media group only when it has entries; the install flow with its answers, the placement line and its "Change" (the Files disk, or keep files with the databases); an app that is waiting for a disk or needs attention.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Disk, PrebuiltEntry, SuiteApp } from '@/api';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { useSuiteStore } from '@/stores/suiteStore';
import { PrebuiltPage } from './PrebuiltPage';

vi.mock('@frameer/shell/useShellMode', () => ({ useIsMobile: () => false }));
const api = vi.hoisted(() => ({ listPrebuilt: vi.fn(), listSuite: vi.fn(), listDisks: vi.fn(), installSuiteApp: vi.fn(), getIdentity: vi.fn(), listAppRoutes: vi.fn(), getClaimLink: vi.fn(), listMoves: vi.fn(), planMove: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const system = { serial: 'S1', name: 'system' };
const data1 = { serial: 'S2', name: 'data1' };

const entry = (id: string, name: string, extra: Partial<PrebuiltEntry> = {}): PrebuiltEntry => ({
  id,
  name,
  summary: `${name} does things.`,
  section: 'yard',
  image: `ghcr.io/jessevl/${id}`,
  webPort: 1,
  files: [],
  state: 'not-installed',
  version: 'latest',
  minimum: '1.0.0',
  placement: { state: system, files: data1 },
  installPath: `/api/yard/suite/${id}/install`,
  ...extra,
});

const suiteApp = (id: SuiteApp['id'], name: string, extra: Partial<SuiteApp> = {}): SuiteApp => ({ id, name, summary: '', version: 'latest', image: 'x', port: 1, installed: false, state: '', claim: 'none', dbAdminAvailable: false, dbAdmin: false, ...extra });

const disk = (serial: string, name: string, role: 'system' | 'data'): Disk => ({ serial, name, role, size: 8e12, use: role === 'system' ? ['apps'] : ['files'], attached: true, mounted: true, ejected: false }) as unknown as Disk;

beforeEach(() => {
  vi.clearAllMocks();
  useSuiteStore.getState().reset();
  useCatalogueStore.getState().reset();
  api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift'), entry('harbour', 'Harbour'), entry('lighthouse', 'Lighthouse')]);
  api.listSuite.mockResolvedValue([suiteApp('drift', 'Drift'), suiteApp('harbour', 'Harbour'), suiteApp('lighthouse', 'Lighthouse')]);
  api.listDisks.mockResolvedValue({ disks: [disk('S1', 'system', 'system'), disk('S2', 'data1', 'data')] });
  api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'Europe/Amsterdam', timezones: [] });
  api.listAppRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: ['harbour', 'drift', 'lighthouse', 'reel'].map((id) => ({ id, app: id, host: `${id}.local` })) });
  api.getClaimLink.mockResolvedValue(null);
  api.listMoves.mockResolvedValue([]);
});

describe('PrebuiltPage', () => {
  it('lists the Yard apps with an icon, a line, a state and where they will live', async () => {
    render(<PrebuiltPage />);
    const group = within(await screen.findByRole('region', { name: 'Yard apps' }));
    for (const name of ['Drift', 'Harbour', 'Lighthouse']) {
      expect(group.getByText(`${name} does things.`)).toBeInTheDocument();
      expect(group.getByRole('button', { name: `Install ${name}` })).toBeInTheDocument();
    }
    expect(group.getAllByText('Not installed')).toHaveLength(3);
    expect(group.getAllByText('App data on the system disk · Files on the data1 disk')).toHaveLength(3);
    expect(screen.getByTestId('suite-icon-drift')).toHaveAttribute('aria-hidden', 'true');
    expect(screen.getByRole('heading', { name: 'Pre-built apps' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Back to apps' })).toHaveAttribute('href', '/apps');
  });

  it('lists Reel as a Yard app with its own icon, and installs it through the suite flow', async () => {
    api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift'), entry('reel', 'Reel', { summary: 'Films and series: find, download through SABnzbd, watch.', files: ['/data'] })]);
    api.listSuite.mockResolvedValue([suiteApp('drift', 'Drift'), suiteApp('reel', 'Reel')]);
    render(<PrebuiltPage />);
    const group = within(await screen.findByRole('region', { name: 'Yard apps' }));
    expect(group.getByText('Films and series: find, download through SABnzbd, watch.')).toBeInTheDocument();
    const row = within(screen.getByTestId('prebuilt-row-reel'));
    expect(row.getByTestId('suite-icon-reel')).toBeInTheDocument();
    expect(row.getByRole('button', { name: 'Install Reel' })).toBeInTheDocument();
  });

  it('says "All on" when the state and the files sit together', async () => {
    api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift', { placement: { state: system, files: null } })]);
    render(<PrebuiltPage />);
    expect(await screen.findByText('All on the system disk')).toBeInTheDocument();
  });

  it('shows each state with a word, and Open only for a running app', async () => {
    api.listPrebuilt.mockResolvedValue([
      entry('drift', 'Drift', { state: 'running' }),
      entry('harbour', 'Harbour', { state: 'waiting', waitingFor: ['data1'] }),
      entry('lighthouse', 'Lighthouse', { state: 'attention' }),
    ]);
    api.listSuite.mockResolvedValue([suiteApp('drift', 'Drift', { installed: true, state: 'deployed' }), suiteApp('harbour', 'Harbour', { installed: true, state: 'deployed' }), suiteApp('lighthouse', 'Lighthouse', { installed: true, state: 'deployed' })]);
    render(<PrebuiltPage />);
    const drift = within(await screen.findByTestId('prebuilt-row-drift'));
    expect(drift.getByText('Running')).toBeInTheDocument();
    expect(drift.getByRole('link', { name: /Open/ })).toHaveAttribute('href', 'https://drift.local');
    const harbour = within(screen.getByTestId('prebuilt-row-harbour'));
    expect(harbour.getByText('Waiting for disk data1')).toBeInTheDocument();
    expect(harbour.queryByRole('link', { name: /Open/ })).not.toBeInTheDocument();
    expect(within(screen.getByTestId('prebuilt-row-lighthouse')).getByText('Needs attention')).toBeInTheDocument();
  });

  it('shows Installing while the first deploy runs', async () => {
    api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift', { state: 'installing' })]);
    api.listSuite.mockResolvedValue([suiteApp('drift', 'Drift', { installed: true, state: 'deploying' })]);
    render(<PrebuiltPage />);
    expect(await screen.findByText('Installing')).toBeInTheDocument();
    expect(await screen.findByText('Installing Drift…')).toBeInTheDocument();
  });

  it('has no Media group while the media section is empty, and shows it once it has entries', async () => {
    const { unmount } = render(<PrebuiltPage />);
    await screen.findByRole('region', { name: 'Yard apps' });
    expect(screen.queryByRole('region', { name: 'Media' })).not.toBeInTheDocument();
    unmount();
    useCatalogueStore.getState().reset();
    api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift'), entry('sabnzbd', 'SABnzbd', { section: 'media', state: 'running' })]);
    render(<PrebuiltPage />);
    const media = within(await screen.findByRole('region', { name: 'Media' }));
    expect(media.getByText('SABnzbd')).toBeInTheDocument();
    expect(media.getByText('Running')).toBeInTheDocument();
  });

  it('installs through the suite flow with the answers and the Files disk Yard would pick', async () => {
    api.installSuiteApp.mockResolvedValue({ app: { slug: 'drift' }, jobs: { deploy: 'd', claim: 'c' } });
    render(<PrebuiltPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Install Drift' }));
    const panel = within(screen.getByTestId('prebuilt-row-drift'));
    expect(panel.getByText('App data on the system disk · Files on the data1 disk', { selector: 'span' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByLabelText('Household name')).toHaveValue('Orchard'));
    fireEvent.change(screen.getByLabelText('Your name'), { target: { value: 'Jelle' } });
    fireEvent.change(screen.getByLabelText('Your e-mail'), { target: { value: 'jelle@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Install Drift' }));
    await waitFor(() => expect(api.installSuiteApp).toHaveBeenCalledTimes(1));
    expect(api.installSuiteApp.mock.calls[0]?.[0]).toBe('drift');
    expect(api.installSuiteApp.mock.calls[0]?.[2]).toEqual({});
  });

  it('asks for the answers first', async () => {
    render(<PrebuiltPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Install Drift' }));
    fireEvent.click(screen.getByRole('button', { name: 'Install Drift' }));
    expect(await screen.findByText('Give the admin a name.')).toBeInTheDocument();
    expect(api.installSuiteApp).not.toHaveBeenCalled();
  });

  it('changes where the files go: keep them with the databases', async () => {
    api.installSuiteApp.mockResolvedValue({ app: { slug: 'drift' }, jobs: { deploy: 'd', claim: 'c' } });
    render(<PrebuiltPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Install Drift' }));
    await waitFor(() => expect(useCatalogueStore.getState().disks).toHaveLength(2));
    fireEvent.click(screen.getByRole('button', { name: 'Change' }));
    expect(screen.getByRole('radio', { name: 'data1' })).toBeChecked();
    fireEvent.click(screen.getByRole('radio', { name: 'Keep files with the databases' }));
    expect(within(screen.getByTestId('prebuilt-row-drift')).getAllByText('All on the system disk').length).toBeGreaterThan(0);
    fireEvent.change(screen.getByLabelText('Your name'), { target: { value: 'Jelle' } });
    fireEvent.change(screen.getByLabelText('Your e-mail'), { target: { value: 'jelle@example.com' } });
    await waitFor(() => expect(screen.getByLabelText('Household name')).toHaveValue('Orchard'));
    fireEvent.click(screen.getByRole('button', { name: 'Install Drift' }));
    await waitFor(() => expect(api.installSuiteApp).toHaveBeenCalled());
    expect(api.installSuiteApp.mock.calls[0]?.[2]).toEqual({ keepFilesWithState: true });
  });

  it('offers no Change when there is no other Files disk', async () => {
    api.listDisks.mockResolvedValue({ disks: [disk('S1', 'system', 'system')] });
    api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift', { placement: { state: system, files: null } })]);
    render(<PrebuiltPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Install Drift' }));
    await waitFor(() => expect(useCatalogueStore.getState().disks).toHaveLength(1));
    expect(screen.queryByRole('button', { name: 'Change' })).not.toBeInTheDocument();
  });

  it('offers to move the files that are still inside ./data, and opens the plan sheet', async () => {
    api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift', { state: 'running', placement: { state: system, files: null, filesInState: true } }), entry('harbour', 'Harbour', { state: 'running', placement: { state: system, files: null } })]);
    api.planMove.mockResolvedValue({ id: 'p1', kind: 'app-files', sources: [], destination: '', sourceDisk: 'S1', destDisk: 'S2', app: 'drift', plan: null, state: 'planned' });
    render(<PrebuiltPage />);
    const offer = await screen.findByTestId('files-split-drift');
    expect(offer).toHaveTextContent('Files are on the system disk. Move them to data1 (8 TB)?');
    expect(screen.queryByTestId('files-split-harbour')).not.toBeInTheDocument();
    fireEvent.click(within(offer).getByRole('button', { name: 'Move the files of Drift to data1' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'drift', destDisk: 'S2' })));
  });

  it('shows no offer while a move of the app runs, or when no other Files disk is ready', async () => {
    api.listPrebuilt.mockResolvedValue([entry('drift', 'Drift', { state: 'running', placement: { state: system, files: null, filesInState: true } })]);
    api.listMoves.mockResolvedValue([{ id: 'm1', kind: 'app-files', app: 'drift', state: 'running' }]);
    render(<PrebuiltPage />);
    await screen.findByTestId('prebuilt-row-drift');
    await waitFor(() => expect(api.listMoves).toHaveBeenCalled());
    expect(screen.queryByTestId('files-split-drift')).not.toBeInTheDocument();
  });
});
