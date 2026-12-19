/**
 * @file NamesPanel.test.tsx
 * @description Restoring by name in the restore panel: the names show instead of the hashes, folders open with breadcrumbs, pages are shown but cannot be ticked, the Trash switch and workspace picker ask for the right list, a file downloads, files restore to a folder, and a restore point without names says why in one sentence and keeps the stored files.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, Destination, NameEntry, NamesAnswer } from '@/api';
import { disksList, mapOf, dataDisk, spareDisk, systemDisk } from '@/features/apps/storage/storageFixtures';
import { useDisksStore } from '@/stores/disksStore';
import { useRestoreNamesStore } from '@/stores/restoreNamesStore';
import { useSharesStore } from '@/stores/sharesStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { defaultRestoreName } from '@/ui/folderpick/chooserModel';
import { useRestoreStore } from '@/stores/restoreStore';
import { RestorePanel } from './RestorePanel';

const api = vi.hoisted(() => ({
  listRestorePoints: vi.fn(),
  browseRestorePoint: vi.fn(),
  getNames: vi.fn(),
  listNames: vi.fn(),
  prepareDownload: vi.fn(),
  openDownload: vi.fn(),
  restoreNames: vi.fn(),
  getStorageMap: vi.fn(),
  browseDisk: vi.fn(),
  listDisks: vi.fn(),
  listShares: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const dest: Destination = { id: 'd1', name: 'backup-usb', kind: 'usb', config: {}, hasCredentials: false, ownPassword: false, initialisedAt: '', lastCheck: null, usage: null, available: true, reason: '', jobs: 1, gone: false, address: '/mnt/usb' };
const job: BackupJob = {
  id: 'b1', name: 'Drift', enabled: true, system: false, sources: { apps: [{ slug: 'drift', consistency: 'auto' }], folders: [], settings: false }, destinations: ['d1'],
  schedule: { kind: 'daily', time: '02:00' }, retention: { daily: 7, weekly: 4, monthly: 12 }, dumpMode: 'auto',
  status: { running: false, nextRun: '', status: 'succeeded', destinations: [] },
};
const point = { id: 's1', shortId: 's1', time: '2026-12-08T03:00:00Z', hostname: 'yard', paths: [], tags: [], bytes: 5000, added: 0, source: 'app:drift', job: 'b1', preUpdate: false };

const entry = (name: string, kind: NameEntry['kind'], extra: Partial<NameEntry> = {}): NameEntry => ({ name, kind, path: extra.path ?? name, size: 0, restorable: kind !== 'native', ...extra });
const docs = [
  entry('Tax returns', 'dir', { size: 482113, files: 1, modified: '2026-03-02T09:00:00Z' }),
  entry('Café menu.txt', 'file', { path: 'Docs/Café menu.txt', size: 11, modified: '2026-03-02T09:00:00Z' }),
  entry('Meeting notes.dpage', 'native', { path: 'Docs/Meeting notes.dpage' }),
];
const rootEntries = [entry('Docs', 'dir', { size: 482154, files: 3 }), entry('readme.md', 'file', { size: 6 })];
const names: NamesAnswer = {
  available: true,
  workspaces: [
    { id: 'w1', name: 'Personal', files: 8, bytes: 900000 },
    { id: 'w2', name: 'Family', files: 1, bytes: 16 },
  ],
};

function mount() {
  return render(<RestorePanel job={job} destinations={[dest]} appNames={{ drift: 'Drift' }} />);
}

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = '';
  useRestoreStore.setState({ points: null, held: null, heldFor: '', files: null, dir: '', error: null });
  useRestoreNamesStore.getState().reset();
  const map = mapOf(systemDisk, dataDisk, spareDisk);
  useStorageMapStore.setState({ map, error: null });
  useDisksStore.setState({ list: disksList as never });
  useSharesStore.setState({ shares: [], loaded: true });
  api.getStorageMap.mockResolvedValue(map);
  api.listDisks.mockResolvedValue(disksList);
  api.listShares.mockResolvedValue({ shares: [], status: { setup: { state: 'ready', error: '', job: '' }, host: '', error: '', discoveryError: '', applied: '', interfaces: [] } });
  api.browseDisk.mockImplementation(async (_disk: string, p: string) => ({ disk: 'D1', path: p, truncated: false, folders: p === '' || p === 'Photos' ? [{ name: p === '' ? 'Photos' : '2024', entries: 3 }] : [] }));
  api.listRestorePoints.mockResolvedValue([point]);
  api.browseRestorePoint.mockResolvedValue([{ name: 'ab', type: 'dir', path: '/mnt/data1/apps/drift/data/storage/blobs/ab', size: 0, mtime: '' }]);
  api.getNames.mockResolvedValue(names);
  api.listNames.mockImplementation(async (_d: string, _s: string, q: { dir?: string }) => ({ entries: q.dir === 'Docs' ? docs : rootEntries, total: 2, truncated: false }));
  api.getJob.mockResolvedValue({ id: 'j1', kind: 'backup.restore', resource: '', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '' });
});

async function openSomeFiles() {
  mount();
  fireEvent.click(await screen.findByRole('radio', { name: /Some files/ }));
}

describe('a restore point with names', () => {
  it('shows the names instead of the hashes, opens a folder and goes back by the breadcrumbs', async () => {
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    expect(await within(browser).findByText('readme.md')).toBeInTheDocument();
    expect(api.getNames).toHaveBeenCalledWith('d1', 's1');
    expect(api.listNames).toHaveBeenCalledWith('d1', 's1', { workspace: 'w1', dir: '', trash: false });
    expect(screen.queryByLabelText('Files in the restore point')?.textContent).not.toContain('blobs');
    expect(within(browser).getByText('3 files · 482 KB')).toBeInTheDocument();

    fireEvent.click(within(browser).getByRole('button', { name: 'Docs' }));
    expect(await within(browser).findByText('Café menu.txt')).toBeInTheDocument();
    expect(api.listNames).toHaveBeenLastCalledWith('d1', 's1', { workspace: 'w1', dir: 'Docs', trash: false });
    const crumbs = within(browser).getByRole('navigation', { name: 'Location' });
    expect(crumbs).toHaveTextContent('Personal');
    expect(crumbs).toHaveTextContent('Docs');
    fireEvent.click(within(crumbs).getByRole('button', { name: 'Personal' }));
    expect(await within(browser).findByText('readme.md')).toBeInTheDocument();
  });

  it('shows pages and task lists but does not let them be ticked, with a short hint', async () => {
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    fireEvent.click(await within(browser).findByRole('button', { name: 'Docs' }));
    const page = await within(browser).findByTestId('name-Docs/Meeting notes.dpage');
    expect(within(page).queryByRole('checkbox')).toBeNull();
    expect(page).toHaveTextContent('comes back with a full restore of the app');
    expect(within(browser).getByText(/Pages and task lists are listed but cannot be chosen/)).toBeInTheDocument();
    expect(within(browser).getByRole('checkbox', { name: 'Choose Café menu.txt' })).toBeInTheDocument();
  });

  it('asks for the trash and for another workspace', async () => {
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    await within(browser).findByText('readme.md');
    fireEvent.click(within(browser).getByRole('switch', { name: 'Trash' }));
    await waitFor(() => expect(api.listNames).toHaveBeenLastCalledWith('d1', 's1', { workspace: 'w1', dir: '', trash: true }));
    fireEvent.change(within(browser).getByRole('combobox', { name: 'Workspace' }), { target: { value: 'w2' } });
    await waitFor(() => expect(api.listNames).toHaveBeenLastCalledWith('d1', 's1', { workspace: 'w2', dir: '', trash: false }));
  });

  it('downloads the one chosen file: says it is finding it, then hands the link to the browser', async () => {
    let answer: (t: unknown) => void = () => undefined;
    api.prepareDownload.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    fireEvent.click(await within(browser).findByRole('checkbox', { name: 'Choose readme.md' }));
    fireEvent.click(screen.getByRole('button', { name: 'Download' }));
    await waitFor(() => expect(api.prepareDownload).toHaveBeenCalledWith({ destination: 'd1', snapshot: 's1', path: 'readme.md', names: true, workspace: 'w1', trash: false }));
    expect(await screen.findByText(/Finding readme.md in the backup/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Finding…' })).toBeDisabled();
    answer({ url: '/api/yard/backups/downloads/t1', name: 'readme.md', size: 2_400_000, folder: false, expires: '' });
    expect(await screen.findByText(/is downloading/)).toHaveTextContent('readme.md (2.4 MB) is downloading. Your browser’s downloads show how far it is.');
    expect(api.openDownload).toHaveBeenCalledWith('/api/yard/backups/downloads/t1');
    expect(screen.getByRole('button', { name: 'Download' })).toBeEnabled();
  });

  it('says why a download was refused', async () => {
    api.prepareDownload.mockRejectedValue(Object.assign(new Error('x'), { status: 400, response: { message: 'Pages and task lists come back with a full restore of the app.' } }));
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    fireEvent.click(await within(browser).findByRole('checkbox', { name: 'Choose readme.md' }));
    fireEvent.click(screen.getByRole('button', { name: 'Download' }));
    expect(await screen.findByText(/full restore of the app|could not prepare/)).toBeInTheDocument();
    expect(api.openDownload).not.toHaveBeenCalled();
  });

  it('restores the chosen items to a folder and shows what the job wrote', async () => {
    api.restoreNames.mockResolvedValue({ jobId: 'j1' });
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    fireEvent.click(await within(browser).findByRole('checkbox', { name: 'Choose Docs' }));
    fireEvent.click(within(browser).getByRole('checkbox', { name: 'Choose readme.md' }));
    const actions = screen.getByTestId('names-actions');
    expect(within(actions).getByRole('button', { name: 'Download' })).toBeDisabled();
    fireEvent.click(within(actions).getByRole('radio', { name: /Copy to a folder/ }));
    const start = within(actions).getByRole('button', { name: 'Copy 2 items' });
    expect(start).toBeDisabled();
    // Pick one of Yard's folders, go into a subfolder: the files go into a new folder named by the day.
    fireEvent.click(within(actions).getByRole('button', { name: 'Photos, shared' }));
    expect(await within(actions).findByRole('button', { name: '2024' })).toBeInTheDocument();
    expect(api.browseDisk).toHaveBeenLastCalledWith('D1', 'Photos');
    fireEvent.click(within(actions).getByRole('button', { name: '2024' }));
    const target = `/mnt/data1/Photos/2024/${defaultRestoreName()}`;
    expect(await within(actions).findByTestId('chooser-target')).toHaveTextContent(target);
    fireEvent.click(start);
    await waitFor(() => expect(api.restoreNames).toHaveBeenCalledWith({ destination: 'd1', snapshot: 's1', workspace: 'w1', paths: ['Docs', 'readme.md'], trash: false, target, appName: 'Drift' }));
    expect(within(actions).queryByRole('button', { name: /Copy .* items/ })).toBeNull();
    expect(await within(actions).findByTestId('job-outcome')).toBeInTheDocument();
  });

  it('takes a typed path under Somewhere else and an empty name puts the files straight in', async () => {
    api.restoreNames.mockResolvedValue({ jobId: 'j1' });
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    fireEvent.click(await within(browser).findByRole('checkbox', { name: 'Choose readme.md' }));
    const actions = screen.getByTestId('names-actions');
    fireEvent.click(within(actions).getByRole('radio', { name: /Copy to a folder/ }));
    fireEvent.click(within(actions).getByRole('button', { name: 'Somewhere else…' }));
    fireEvent.change(within(actions).getByLabelText('Folder on the box'), { target: { value: '/media/usb/restore' } });
    fireEvent.change(within(actions).getByLabelText('New folder for the files'), { target: { value: '' } });
    fireEvent.click(within(actions).getByRole('button', { name: 'Copy 1 item' }));
    await waitFor(() => expect(api.restoreNames).toHaveBeenCalledWith(expect.objectContaining({ target: '/media/usb/restore' })));
  });

  it('says up front what each choice does, and that the files are not put back into the app', async () => {
    mount();
    await waitFor(() => expect(screen.getByTestId('restore-intro')).toHaveTextContent('They are not put back into Drift.'));
    expect(screen.getByTestId('restore-intro')).toHaveTextContent('Choose Everything to put Drift back as it was');
    fireEvent.click(await screen.findByRole('radio', { name: /Some files/ }));
    expect(await screen.findByText('Copy to a folder or download')).toBeInTheDocument();
    expect(screen.queryByText('Put it back or download it')).toBeNull();
    expect(screen.getByRole('radio', { name: /Some files/ })).toHaveAccessibleName(/not put back into Drift/);
  });

  it('keeps a way to the stored files', async () => {
    await openSomeFiles();
    const browser = await screen.findByTestId('names-browser');
    fireEvent.click(await within(browser).findByRole('button', { name: 'Show stored files' }));
    expect(await screen.findByText('ab')).toBeInTheDocument();
    expect(screen.queryByTestId('names-browser')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show names' }));
    expect(await screen.findByTestId('names-browser')).toBeInTheDocument();
  });
});

describe('a restore point without names', () => {
  it('says why in one sentence and shows the stored files as before', async () => {
    api.getNames.mockResolvedValue({ available: false, reason: 'This restore point was made before the app wrote its list of file names, so only the stored files can be shown.', workspaces: [] });
    await openSomeFiles();
    expect(await screen.findByText(/made before the app wrote its list of file names/)).toBeInTheDocument();
    expect(await screen.findByText('ab')).toBeInTheDocument();
    expect(screen.queryByTestId('names-browser')).toBeNull();
    expect(api.listNames).not.toHaveBeenCalled();
  });

  it('stays quiet for an app that publishes no names', async () => {
    api.getNames.mockResolvedValue({ available: false, workspaces: [] });
    await openSomeFiles();
    expect(await screen.findByText('ab')).toBeInTheDocument();
    expect(screen.queryByText(/list of file names/)).toBeNull();
  });
});
