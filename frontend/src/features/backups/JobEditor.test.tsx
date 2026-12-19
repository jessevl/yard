/**
 * @file JobEditor.test.tsx
 * @description New backup: the name is suggested from what was picked and sits with the other fields, Create works without typing it, and a missing choice is said in the app's own words (the form never leaves it to the browser). An app's own files folder is offered with the app behind a switch, never as a folder of its own, and a folder an app only uses says it is not part of the app's backup, with Add.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Coverage, Destination } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { JobEditor } from './JobEditor';

const storage = vi.hoisted(() => ({ map: null as unknown }));
vi.mock('@/lib/useStorageMap', () => ({ useStorageMap: () => ({ map: storage.map }) }));

const DRIFT_FILES = '/mnt/files/apps/drift/storage';
const MEDIA = '/mnt/files/media-stack';
const part = (path: string, label: string) => ({ kind: 'folder', path, label, bytes: 1_000_000_000, backup: { state: 'uncovered' }, apps: [] });
const coverage: Coverage = {
  uncovered: 0,
  items: [
    { kind: 'app', ref: 'drift', name: 'Drift', jobs: [], covered: false, ignored: false, files: [{ path: DRIFT_FILES, name: 'Drift files' }] },
    { kind: 'app', ref: 'reel', name: 'Reel', jobs: [], covered: false, ignored: false, uses: [{ path: MEDIA, name: 'Media stack' }] },
    { kind: 'folder', ref: DRIFT_FILES, name: 'Drift files', jobs: [], covered: false, ignored: false, owner: 'drift' },
    { kind: 'folder', ref: MEDIA, name: 'Media stack', jobs: [], covered: false, ignored: false },
  ],
};

const usb = { id: 'd1', name: 'USB disk', kind: 'usb', available: true, config: {} } as unknown as Destination;

beforeEach(() => {
  storage.map = null;
  useBackupsStore.setState({ coverage: null });
  useAppsStore.setState({ list: { apps: [{ slug: 'immich', name: 'Immich', managed: true }] } as never, loadList: () => Promise.resolve() } as never);
});

describe('JobEditor', () => {
  it('suggests the name from the choices and creates with it', async () => {
    const save = vi.spyOn(useBackupsStore.getState(), 'saveJob').mockResolvedValue(null);
    const close = vi.fn();
    render(<JobEditor destinations={[usb]} preset={{ apps: ['immich'] }} onClose={close} />);
    expect(screen.getByLabelText('Name')).toHaveValue('Immich to USB disk, nightly');
    expect(screen.getByLabelText('Name')).not.toBeRequired();
    fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(save).toHaveBeenCalledWith(expect.objectContaining({ name: 'Immich to USB disk, nightly' }), undefined);
    save.mockRestore();
  });

  it('keeps a name the person typed and says what is missing in its own words', () => {
    render(<JobEditor destinations={[usb, { ...usb, id: 'd2', name: 'Cloud' }]} onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    expect(screen.getByRole('alert')).toHaveTextContent('Choose what to back up and where, or type a name.');
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Mine' } });
    expect(screen.getByLabelText('Name')).toHaveValue('Mine');
  });

  it('offers an app’s own files with the app, behind a switch, and a folder the app uses with Add', async () => {
    storage.map = { disks: [{ name: 'files', parts: [part(DRIFT_FILES, 'Drift files'), part(MEDIA, 'Media stack')] }] };
    useBackupsStore.setState({ coverage });
    useAppsStore.setState({ list: { apps: [{ slug: 'drift', name: 'Drift', managed: true }, { slug: 'reel', name: 'Reel', managed: true }] } as never });
    const save = vi.spyOn(useBackupsStore.getState(), 'saveJob').mockResolvedValue(null);
    render(<JobEditor destinations={[usb]} preset={{ apps: ['drift', 'reel'] }} onClose={vi.fn()} />);

    const files = screen.getByRole('switch', { name: 'Back up Drift files with Drift' });
    expect(files).toBeChecked();
    expect(screen.getByText('Comes with Drift: a restore brings these back too.')).toBeInTheDocument();
    fireEvent.click(files);
    expect(screen.getByText('Left out. Restoring Drift brings back its data, not these files.')).toBeInTheDocument();

    expect(screen.getByText('Reel uses this folder. It is not part of Reel’s backup.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Add Media stack to this backup' }));
    expect(screen.getByText('Reel uses this folder. Also in this backup, as a folder.')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await waitFor(() => expect(save).toHaveBeenCalled());
    const input = save.mock.calls[0]?.[0];
    expect(input?.sources.apps).toEqual([
      { slug: 'drift', consistency: 'auto', skipFiles: true },
      { slug: 'reel', consistency: 'auto' },
    ]);
    expect(input?.sources.folders).toEqual([MEDIA]);
    save.mockRestore();
  });

  it('does not offer an app’s own files folder as a folder of its own', () => {
    storage.map = { disks: [{ name: 'files', parts: [part(DRIFT_FILES, 'Drift files'), part(MEDIA, 'Media stack')] }] };
    useBackupsStore.setState({ coverage });
    useAppsStore.setState({ list: { apps: [{ slug: 'drift', name: 'Drift', managed: true }] } as never });
    render(<JobEditor destinations={[usb]} onClose={vi.fn()} />);
    const picker = screen.getByTestId('job-picker');
    expect(picker).toHaveTextContent('Media stack');
    expect(screen.queryByRole('button', { name: 'Add Drift files' })).not.toBeInTheDocument();
    expect(picker).toHaveTextContent('App data, settings and Drift files');
  });
});
