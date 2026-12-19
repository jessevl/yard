/**
 * @file bring.test.tsx
 * @description The wizard's Bring data in step: it lists the top-level folders of a disk that was kept with files and is mounted (through browse), each with a tick box and a destination menu; "Copy" plans a copy-in per ticked folder with the right destination (a new folder, "<name> for Drift", the media library's "Media") and starts them only when every plan passes; a failing plan starts nothing and says why; Skip leaves the step; a box with no such disk says so. The request builders are tested on their own.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setDisksClient, type DisksClient, type SetupDisk } from '@/api';
import { move, plan } from '@/lib/moveFixtures';
import { useMovesStore } from '@/stores/movesStore';
import { useWizardStore } from '@/stores/wizardStore';
import { BringStep } from './BringStep';
import { copyInRequest, folderName, receivingDisk, sourceDisks } from './bringPlan';
import { stageOf } from '@/pictures/firstrun/stage';

const api = vi.hoisted(() => ({ browseDisk: vi.fn(), planMove: vi.fn(), startMove: vi.fn(), patchWizard: vi.fn(), installRsync: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const FUTURE = '2999-01-01T00:00:00Z';
const usb: SetupDisk = { id: 'USB1', name: 'WD Elements', model: 'WD Elements', sizeBytes: 5e12, hasData: true, fs: 'ntfs', mountPoint: '/mnt/usb', system: false, use: [], suggestedUse: [], freeBytes: 3e12 };
const data1: SetupDisk = { id: 'D1', name: 'data1', model: 'WD Red', sizeBytes: 8e12, hasData: false, fs: 'ext4', mountPoint: '/mnt/data1', system: false, use: ['files'], suggestedUse: [], freeBytes: 7e12 };
const sys: SetupDisk = { id: 'SYS', name: 'system', model: 'Samsung', sizeBytes: 5e11, hasData: true, fs: 'ext4', mountPoint: '/', system: true, use: ['apps'], suggestedUse: [], freeBytes: 3e11 };

function client(disks: SetupDisk[] | null): DisksClient {
  return { list: async () => disks, apply: vi.fn(), setUse: vi.fn() };
}

beforeEach(() => {
  vi.clearAllMocks();
  useMovesStore.setState({ moves: null, error: null, actionError: null });
  useWizardStore.setState({ steps: { name: 'done', disks: 'done', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' }, finished: false, error: null });
  api.browseDisk.mockResolvedValue({ disk: 'USB1', path: '', folders: [{ name: 'Photos', entries: 1200 }, { name: 'Drive', entries: 40 }, { name: 'video', entries: 9 }], truncated: false });
  api.planMove.mockImplementation(async () => move({ id: `m${api.planMove.mock.calls.length}`, kind: 'copy-in', plan: plan({ expires: FUTURE }) }));
  api.startMove.mockImplementation(async (id: string) => move({ id, state: 'queued' }));
  api.patchWizard.mockResolvedValue({ finished: false, steps: { name: 'done', disks: 'done', bring: 'done', reach: 'todo', backups: 'todo', app: 'todo' } });
  setDisksClient(client([sys, usb, data1]));
});

describe('request builders', () => {
  it('finds the disk to bring in and the Files disk that receives it', () => {
    expect(sourceDisks([sys, usb, data1]).map((d) => d.id)).toEqual(['USB1']);
    expect(receivingDisk([sys, usb, data1], usb)?.id).toBe('D1');
    expect(receivingDisk([usb], usb)).toBeNull();
  });
  it('names the destination folder for each choice', () => {
    expect(folderName('Drive', 'folder')).toBe('Drive');
    expect(folderName('Drive', 'drift')).toBe('Drive for Drift');
    expect(folderName('video', 'media')).toBe('Media');
    expect(copyInRequest(usb, 'Drive', 'drift', data1)).toEqual({ kind: 'copy-in', sources: ['/mnt/usb/Drive'], destDisk: 'D1', destPath: 'Drive for Drift', options: { newFolder: 'Drive for Drift', verifyChecksum: true, lowPriority: true } });
    expect(copyInRequest(usb, 'x', 'folder', { ...data1, system: true }).destPath).toBe('srv/x');
  });
  it('keeps the picture on the disks stage', () => {
    expect(stageOf({ step: 'bring', accountForm: false })).toBe('disks');
  });
});

describe('BringStep', () => {
  it('lists the folders with tick boxes and plans and starts one copy per ticked folder', async () => {
    const onDone = vi.fn();
    render(<BringStep onDone={onDone} onSkip={() => undefined} />);
    expect(await screen.findByRole('heading', { name: 'Bring in files from WD Elements' })).toBeInTheDocument();
    expect(api.browseDisk).toHaveBeenCalledWith('USB1');
    const copy = screen.getByRole('button', { name: 'Copy' });
    expect(copy).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox', { name: /Photos/ }));
    fireEvent.click(screen.getByRole('checkbox', { name: /Drive/ }));
    fireEvent.click(screen.getByRole('checkbox', { name: /video/ }));
    fireEvent.change(screen.getByLabelText('Where Drive goes'), { target: { value: 'drift' } });
    fireEvent.change(screen.getByLabelText('Where video goes'), { target: { value: 'media' } });
    // The sizing asks for the three folders first, one at a time; on a slow box that takes longer than the clicks above, and the
    // order of the requests below is only meaningful once it has asked. (A Copy pressed earlier shares the plan being asked for:
    // see the test after this one.)
    await waitFor(() => expect(api.planMove).toHaveBeenCalledTimes(3));
    fireEvent.click(screen.getByRole('button', { name: 'Copy 3 folders' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    // The three sizing plans (a new folder each) come first; Photos keeps its plan, and Drive and video, whose destination changed, are planned again.
    const requests = api.planMove.mock.calls.map((c) => c[0]);
    expect(requests.map((r) => [r.sources[0], r.destPath, r.options.newFolder])).toEqual([
      ['/mnt/usb/Photos', 'Photos', 'Photos'],
      ['/mnt/usb/Drive', 'Drive', 'Drive'],
      ['/mnt/usb/video', 'video', 'video'],
      ['/mnt/usb/Drive', 'Drive for Drift', 'Drive for Drift'],
      ['/mnt/usb/video', 'Media', 'Media'],
    ]);
    expect(api.startMove).toHaveBeenCalledTimes(3);
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { bring: 'done' } });
    expect(useMovesStore.getState().moves).toHaveLength(3);
  });

  it('plans a folder once when Copy is pressed while its size is still being counted', async () => {
    let answer: (m: ReturnType<typeof move>) => void = () => undefined;
    api.planMove.mockImplementationOnce(() => new Promise((resolve) => { answer = resolve; }));
    const onDone = vi.fn();
    render(<BringStep onDone={onDone} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: /Photos/ }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledTimes(1));
    fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    // Copy is waiting for the plan the sizing asked for; it must not ask again.
    await new Promise((r) => setTimeout(r, 20));
    expect(api.planMove).toHaveBeenCalledTimes(1);
    answer(move({ id: 'm-photos', kind: 'copy-in', plan: plan({ expires: FUTURE }) }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    const photos = api.planMove.mock.calls.filter((c) => c[0].sources[0] === '/mnt/usb/Photos');
    expect(photos).toHaveLength(1);
    expect(api.startMove).toHaveBeenCalledTimes(1);
    expect(api.startMove).toHaveBeenCalledWith('m-photos');
  });

  it('starts nothing when one plan has a problem, and says which', async () => {
    api.planMove.mockResolvedValueOnce(move({ plan: plan({ expires: FUTURE }) })).mockResolvedValueOnce(move({ plan: plan({ expires: FUTURE, ok: false, problems: ['data1 does not have the room.'] }) }));
    const onDone = vi.fn();
    render(<BringStep onDone={onDone} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: /Photos/ }));
    fireEvent.click(screen.getByRole('checkbox', { name: /Drive/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Copy 2 folders' }));
    const problems = await screen.findByRole('alert', { name: 'Problems' });
    expect(within(problems).getByText('Drive: data1 does not have the room.')).toBeInTheDocument();
    expect(api.startMove).not.toHaveBeenCalled();
    expect(onDone).not.toHaveBeenCalled();
  });

  it('shows each folder\'s size from the plan, counting one at a time', async () => {
    const sizeOf = (bytes: number) => move({ plan: plan({ expires: FUTURE, items: [{ source: 's', dest: 'd', files: 1, bytes, conflicts: 0, totalBytes: bytes }] }) });
    api.planMove.mockResolvedValueOnce(sizeOf(2.5e9)).mockResolvedValueOnce(sizeOf(40e6)).mockRejectedValueOnce(new Error('no'));
    render(<BringStep onDone={() => undefined} onSkip={() => undefined} />);
    const photos = (await screen.findByRole('checkbox', { name: /Photos/ })).closest('label') as HTMLElement;
    await waitFor(() => expect(photos).toHaveTextContent('2.5 GB'));
    const drive = screen.getByRole('checkbox', { name: /Drive/ }).closest('label') as HTMLElement;
    await waitFor(() => expect(drive).toHaveTextContent('40 MB'));
    // A folder the plan could not size still shows what browse knew.
    await waitFor(() => expect(screen.getByRole('checkbox', { name: /video/ }).closest('label')).toHaveTextContent('9 items'));
    expect(photos).not.toHaveTextContent('items');
  });

  it('says once that rsync is missing and offers to install it', async () => {
    const missing = move({ plan: plan({ ok: false, rsyncMissing: true, problems: ['rsync is not installed on this server, and a move needs it.'] }) });
    api.planMove.mockResolvedValue(missing);
    render(<BringStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('checkbox', { name: /Photos/ }));
    fireEvent.click(screen.getByRole('checkbox', { name: /Drive/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Copy 2 folders' }));
    const problems = await screen.findByRole('alert', { name: 'Problems' });
    expect(within(problems).getAllByRole('listitem')).toHaveLength(1);
    expect(within(problems).getByText(/rsync is not installed/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Install rsync' })).toBeInTheDocument();
    expect(api.startMove).not.toHaveBeenCalled();
  });

  it('can be skipped', async () => {
    const onSkip = vi.fn();
    render(<BringStep onDone={() => undefined} onSkip={onSkip} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Skip for now' }));
    expect(onSkip).toHaveBeenCalled();
  });

  it('says so when no disk with files is connected', async () => {
    setDisksClient(client([sys, data1]));
    const onSkip = vi.fn();
    render(<BringStep onDone={() => undefined} onSkip={onSkip} />);
    expect(await screen.findByTestId('bring-none')).toHaveTextContent('No disk with files on it is connected');
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(onSkip).toHaveBeenCalled();
  });
});
