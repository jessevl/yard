/**
 * @file NamesIntoApp.test.tsx
 * @description "Back into <app>" in the restore panel: the card is the first choice of the last step when the app takes files back, says what will happen, starts the job with the chosen paths and no typed confirmation, ends with "Done. N files are back in Drift." and the log's lines and a way to open the app; when the app cannot take them the card gives its reason or is not there and the older texts stay.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, Destination, NamesAnswer } from '@/api';
import { disksList, mapOf, dataDisk, spareDisk, systemDisk } from '@/features/apps/storage/storageFixtures';
import { useDisksStore } from '@/stores/disksStore';
import { useRestoreNamesStore } from '@/stores/restoreNamesStore';
import { useRestoreStore } from '@/stores/restoreStore';
import { useSharesStore } from '@/stores/sharesStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { RestorePanel } from './RestorePanel';
import { copyLine, intoDone, introText, lastStepTitle, putBackCount, someLine } from './restoreText';

const api = vi.hoisted(() => ({
  listRestorePoints: vi.fn(),
  browseRestorePoint: vi.fn(),
  getNames: vi.fn(),
  listNames: vi.fn(),
  restoreNames: vi.fn(),
  restoreIntoApp: vi.fn(),
  getStorageMap: vi.fn(),
  listDisks: vi.fn(),
  listShares: vi.fn(),
  getSuiteSwitcher: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(),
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
const named = (intoApp?: NamesAnswer['intoApp']): NamesAnswer => ({ available: true, intoApp, workspaces: [{ id: 'w1', name: 'Personal', files: 3, bytes: 900 }] });
const entries = [
  { name: 'Docs', kind: 'dir' as const, path: 'Docs', size: 10, files: 2, restorable: true },
  { name: 'readme.md', kind: 'file' as const, path: 'readme.md', size: 6, restorable: true },
];
const finished = { id: 'j1', kind: 'backup.restore', resource: '', status: 'succeeded', progress: 100, message: '', actor: '', error: '', created: '', started: '', finished: '' };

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
  api.listRestorePoints.mockResolvedValue([point]);
  api.browseRestorePoint.mockResolvedValue([]);
  api.listNames.mockResolvedValue({ entries, total: 2, truncated: false });
  api.getSuiteSwitcher.mockResolvedValue({ apps: [{ id: 'drift', name: 'Drift', url: 'https://drift.home' }] });
  api.getJob.mockResolvedValue(finished);
  api.followJobLog.mockImplementation((_id: string, h: { onLine: (l: string) => void; onEnd: (j?: unknown) => void }) => {
    for (const l of ['2026-12-08T10:00:00Z Put back 4 files into Drift.', '2026-12-08T10:00:00Z 1 file was already there and was left as it is.', '2026-12-08T10:00:00Z “budget.txt” came back as “budget (2).txt” because another file has that name now.', '2026-12-08T10:00:00Z Finished.']) h.onLine(l);
    h.onEnd(finished);
    return () => undefined;
  });
});

async function chooseFiles(names: NamesAnswer) {
  api.getNames.mockResolvedValue(names);
  render(<RestorePanel job={job} destinations={[dest]} appNames={{ drift: 'Drift' }} />);
  fireEvent.click(await screen.findByRole('radio', { name: /Some files/ }));
  const browser = await screen.findByTestId('names-browser');
  fireEvent.click(await within(browser).findByRole('checkbox', { name: 'Choose Docs' }));
  fireEvent.click(within(browser).getByRole('checkbox', { name: 'Choose readme.md' }));
  return screen.getByTestId('names-actions');
}

describe('Back into the app', () => {
  it('is the first choice, says what will happen, starts with the chosen paths and needs no typed confirmation', async () => {
    api.restoreIntoApp.mockResolvedValue({ jobId: 'j1' });
    const actions = await chooseFiles(named({ available: true }));
    const radios = within(actions).getAllByRole('radio');
    expect(radios[0]).toHaveAccessibleName(/Back into Drift/);
    expect(radios[0]).toHaveAccessibleName(/The chosen files go back into their folders in Drift\. Nothing there is replaced\./);
    expect(radios[1]).toHaveAccessibleName(/Copy to a folder/);
    expect(within(actions).queryByText(/Pages, task lists and whiteboards are not included/)).toBeNull();
    fireEvent.click(within(actions).getByRole('radio', { name: /Back into Drift/ }));
    expect(within(actions).getByText('A file that is still there unchanged is skipped. If another file has the same name now, the restored one gets “(2)”. Pages, task lists and whiteboards are not included: they come back when you restore all of Drift.')).toBeInTheDocument();
    expect(within(actions).queryByRole('textbox')).toBeNull();
    fireEvent.click(within(actions).getByRole('button', { name: 'Put back 2 items' }));
    await waitFor(() => expect(api.restoreIntoApp).toHaveBeenCalledWith({ destination: 'd1', snapshot: 's1', workspace: 'w1', paths: ['Docs', 'readme.md'], trash: false }));
    expect(api.restoreNames).not.toHaveBeenCalled();
    // The finished state: the count, the log's lines and a way to open the app.
    expect(await within(actions).findByText('Done. 4 files are back in Drift.')).toBeInTheDocument();
    const lines = within(actions).getByRole('list', { name: 'What was restored' });
    expect(within(lines).getByText('1 file was already there and was left as it is.')).toBeInTheDocument();
    expect(within(lines).getByText(/“budget.txt” came back as “budget \(2\).txt”/)).toBeInTheDocument();
    expect(within(lines).queryByText('Finished.')).toBeNull();
    await waitFor(() => expect(within(actions).getByRole('link', { name: /Open Drift/ })).toHaveAttribute('href', 'https://drift.home'));
  });

  it('updates the intro, the step title and the line under Some files only when the app takes files back', async () => {
    await chooseFiles(named({ available: true }));
    expect(screen.getByTestId('restore-intro')).toHaveTextContent('they can go straight back into Drift, be copied to a folder on this box under their own names, or be downloaded');
    expect(screen.getByText('Put back, copy or download')).toBeInTheDocument();
    expect(screen.getByText(/2 chosen · put back into Drift, copied to a folder or downloaded/)).toBeInTheDocument();
  });

  it('keeps the older texts and shows the reason when the app cannot take files now', async () => {
    const actions = await chooseFiles(named({ available: false, reason: 'Start Drift first.' }));
    const card = within(actions).getByRole('radio', { name: /Back into Drift/ });
    expect(card).toBeDisabled();
    expect(card).toHaveAccessibleName(/Start Drift first\./);
    expect(screen.getByTestId('restore-intro')).toHaveTextContent('They are not put back into Drift.');
    expect(screen.getByText('Copy to a folder or download')).toBeInTheDocument();
    expect(within(actions).getByRole('radio', { name: /Copy to a folder.*They are not put back into Drift; to do that, restore Everything\./ })).toBeInTheDocument();
  });

  it('is not there at all for an app that does not take files back', async () => {
    const actions = await chooseFiles(named());
    expect(within(actions).queryByRole('radio', { name: /Back into/ })).toBeNull();
    expect(within(actions).getAllByRole('radio')).toHaveLength(1);
  });

  it('says why nothing started when the request fails', async () => {
    api.restoreIntoApp.mockRejectedValue(new Error('no'));
    const actions = await chooseFiles(named({ available: true }));
    fireEvent.click(within(actions).getByRole('radio', { name: /Back into Drift/ }));
    fireEvent.click(within(actions).getByRole('button', { name: 'Put back 2 items' }));
    expect(await within(actions).findByText(/Yard could not start putting the files back|no/)).toBeInTheDocument();
    expect(screen.queryByTestId('job-outcome')).toBeNull();
  });
});

describe('the words', () => {
  const can = { appName: 'Drift', byName: true, some: true };
  it('are as before without into-app and new with it', () => {
    expect(lastStepTitle(can)).toBe('Copy to a folder or download');
    expect(lastStepTitle({ ...can, into: true })).toBe('Put back, copy or download');
    expect(lastStepTitle({ ...can, some: false, into: true })).toBe('Put it back');
    expect(introText(can)).toContain('They are not put back into Drift.');
    expect(introText({ ...can, into: true })).not.toContain('not put back');
    expect(someLine(can, 0)).toBe('Copied to a folder on this box, not put back into Drift');
    expect(someLine({ ...can, into: true }, 1)).toBe('1 chosen · put back into Drift, copied to a folder or downloaded');
    expect(copyLine('Drift')).toContain('restore Everything');
    expect(copyLine('Drift', true)).not.toContain('Drift');
  });
  it('count the files the job put back, with singular and zero', () => {
    expect(putBackCount(['x Put back 1 file into Drift.'])).toBe(1);
    expect(putBackCount(['nothing'])).toBeNull();
    expect(intoDone('Drift', ['Put back 1 file into Drift.'])).toBe('Done. 1 file is back in Drift.');
    expect(intoDone('Drift', ['Put back 12 files into Drift.'])).toBe('Done. 12 files are back in Drift.');
    expect(intoDone('Drift', ['Put back 0 files into Drift.'])).toBe('Done. Nothing new needed to go back into Drift.');
    expect(intoDone('Drift', [])).toBe('Done.');
  });
});
