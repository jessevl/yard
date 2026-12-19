/**
 * @file SharesPage.test.tsx
 * @description The Shares screen: the list shows who has access and the Windows path, the editor sends what was chosen (per-person access, no guests with Time Machine), copies the connection paths, and a server refusal is shown as it came.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useSharesStore } from '@/stores/sharesStore';
import { ShareEditor } from './ShareEditor';
import { SharesPage } from './SharesPage';

const MEDIA: api.Share = {
  id: 's1', name: 'Media', folder: 'f1', folderName: 'Media', folderPath: '/mnt/data/Media', guests: false, recycleDays: 30, browseable: true, timeMachine: false, tmQuotaGB: 0,
  access: [{ user: 'u1', linuxName: 'jelle', level: 'write' }],
  paths: { windows: '\\\\orchard\\Media', mac: 'smb://orchard.local/Media' }, sizeBytes: 1_840_000_000_000, flags: ['recycle'], problem: '',
};
const STATUS: api.SharesStatus = { setup: { state: 'ready', error: '', job: '' }, host: 'orchard', error: '', discoveryError: '', applied: '', interfaces: [] };
const FOLDERS = [{ id: 'f1', name: 'Media', disk: '/mnt/data', path: '/mnt/data/Media' }, { id: 'f2', name: 'Time Machine', disk: '/mnt/backup', path: '/mnt/backup/TimeMachine' }];
const PEOPLE: api.SharePerson[] = [{ id: 'u1', linuxName: 'jelle', role: 'admin' }, { id: 'u2', linuxName: 'sam', role: 'member' }];

function stubReload(shares: api.Share[] = []) {
  vi.spyOn(api, 'listShares').mockResolvedValue({ shares, status: STATUS });
  vi.spyOn(api, 'getShareOptions').mockResolvedValue({ folders: FOLDERS, people: PEOPLE });
}

beforeEach(() => {
  vi.restoreAllMocks();
  useSharesStore.setState({ shares: [], status: null, folders: FOLDERS, people: PEOPLE, loaded: true, error: null, warning: null });
});

describe('SharesPage', () => {
  it('lists a share with its Windows path, access, size and flags', async () => {
    stubReload([MEDIA]);
    render(<SharesPage />);
    const row = await screen.findByTestId('share-Media');
    expect(within(row).getByText('\\\\orchard\\Media')).toBeInTheDocument();
    expect(within(row).getAllByText('jelle').length).toBeGreaterThan(0);
    expect(within(row).getByRole('button', { name: 'Copy the Mac address of Media' })).toBeInTheDocument();
    expect(within(row).getByText('1.8 TB')).toBeInTheDocument();
    expect(within(row).getByText('Recycle bin')).toBeInTheDocument();
  });

  it('asks for a folder first when there are none', async () => {
    stubReload();
    useSharesStore.setState({ folders: [] });
    vi.spyOn(api, 'getShareOptions').mockResolvedValue({ folders: [], people: PEOPLE });
    render(<SharesPage />);
    expect(await screen.findByText('Make a folder first')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New share' })).toBeDisabled();
  });

  it('shows the install while Samba is being set up', async () => {
    vi.spyOn(api, 'listShares').mockResolvedValue({ shares: [MEDIA], status: { ...STATUS, setup: { state: 'settingUp', error: '', job: 'j1' } } });
    vi.spyOn(api, 'getShareOptions').mockResolvedValue({ folders: FOLDERS, people: PEOPLE });
    render(<SharesPage />);
    expect(await screen.findByText('Setting up file sharing')).toBeInTheDocument();
  });
});

describe('ShareEditor', () => {
  it('saves a new share with the access chosen per person', async () => {
    const create = vi.spyOn(api, 'createShare').mockResolvedValue({ share: MEDIA });
    stubReload();
    const onClose = vi.fn();
    render(<ShareEditor share={null} onClose={onClose} />);
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Name on the network'), { target: { value: 'Photos' } });
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: 'f1' } });
    fireEvent.click(within(screen.getByRole('group', { name: 'Access for sam' })).getByRole('button', { name: 'Read and write' }));
    fireEvent.click(within(screen.getByRole('group', { name: 'Access for jelle' })).getByRole('button', { name: 'Read' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(create).toHaveBeenCalledWith(expect.objectContaining({
      name: 'Photos', folder: 'f1', guests: false, recycleDays: 0, timeMachine: false,
      access: expect.arrayContaining([{ user: 'u2', level: 'write' }, { user: 'u1', level: 'read' }]),
    }));
  });

  it('turns off guests and the recycle bin when Time Machine is on', () => {
    stubReload();
    render(<ShareEditor share={{ ...MEDIA, guests: true }} onClose={vi.fn()} />);
    expect(screen.getByRole('switch', { name: 'Allow guests' })).toBeEnabled();
    fireEvent.click(screen.getByRole('switch', { name: 'Offer this share to Macs as a backup disk' }));
    expect(screen.getByRole('switch', { name: 'Allow guests' })).toBeDisabled();
    expect(screen.getByRole('switch', { name: 'Allow guests' })).toHaveAttribute('aria-checked', 'false');
    expect(screen.getByRole('switch', { name: 'Keep deleted files' })).toBeDisabled();
    expect(screen.getByLabelText('Size limit (GB)')).toBeInTheDocument();
  });

  it('copies the connection paths of a saved share', async () => {
    stubReload();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    render(<ShareEditor share={MEDIA} onClose={vi.fn()} />);
    expect(screen.getByText('smb://orchard.local/Media')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Copy the Windows path' }));
    expect(writeText).toHaveBeenCalledWith('\\\\orchard\\Media');
  });

  it('shows the server refusal as it came', async () => {
    vi.spyOn(api, 'updateShare').mockRejectedValue(new ClientResponseError({ status: 400, response: { message: 'invalid share: pick one of the folders Yard knows' } }));
    stubReload();
    render(<ShareEditor share={MEDIA} onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('pick one of the folders Yard knows');
  });
});

describe('SharesPage rows', () => {
  it('opens a share from its row and deletes it through a named dialog that says the files stay', async () => {
    stubReload([MEDIA]);
    const del = vi.spyOn(api, 'deleteShare').mockResolvedValue({});
    render(<SharesPage />);
    const row = await screen.findByTestId('share-Media');
    fireEvent.click(within(row).getByRole('button', { name: 'Media' }));
    expect(row).toHaveAttribute('aria-current', 'true');
    fireEvent.click(within(row).getByRole('button', { name: 'Media actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Delete share…' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('stay where they are');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete share' }));
    await waitFor(() => expect(del).toHaveBeenCalledWith('s1'));
  });

  it('shows the Time Machine usage against its limit', async () => {
    stubReload([{ ...MEDIA, name: 'Mac', timeMachine: true, tmQuotaGB: 1000, sizeBytes: 640e9, flags: ['timeMachine'] }]);
    render(<SharesPage />);
    const row = await screen.findByTestId('share-Mac');
    expect(within(row).getByText('640 GB')).toBeInTheDocument();
    expect(within(row).getByText('of 1 TB')).toBeInTheDocument();
  });
});
