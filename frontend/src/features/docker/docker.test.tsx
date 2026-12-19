/**
 * @file docker.test.tsx
 * @description The Docker screens against a mocked API: rows open their panel (and a blocked removal says why), a volume is removed with the typed name and then the one-time token, the volume prune sends the reviewed names with its token and reports what was skipped, an image with a rollback says so before it goes, and a phone gets cards instead of a table.
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DockerContainerRow, DockerImageRow, DockerPages, DockerVolumeRow } from '@/api';
import { useDockerStore } from '@/stores/dockerStore';
import { useStageStore } from '@frameer/shell/stageStore';
import { DockerPage } from './DockerPage';
import { BuildCacheFlow, PruneFlow } from './CleanUp';
import { RemoveImageDialog, RemoveVolumeDialog } from './RemoveDialogs';

const api = vi.hoisted(() => ({
  getDockerPage: vi.fn(),
  getDockerDF: vi.fn(),
  getContainerInspect: vi.fn(),
  getContainerHistory: vi.fn(),
  getImageDetail: vi.fn(),
  getCoverage: vi.fn(),
  getPrunable: vi.fn(),
  confirmVolumeRemoval: vi.fn(),
  removeVolume: vi.fn(),
  confirmVolumePrune: vi.fn(),
  pruneVolumes: vi.fn(),
  pruneBuildCache: vi.fn(),
  removeContainer: vi.fn(),
  runContainerAction: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const phone = vi.hoisted(() => ({ on: false }));
vi.mock('@frameer/shell/useShellMode', async (importOriginal) => ({ ...(await importOriginal<typeof import('@frameer/shell/useShellMode')>()), useIsMobile: () => phone.on }));

const container = (over: Partial<DockerContainerRow>): DockerContainerRow => ({
  id: 'a'.repeat(64), name: 'scratch-1', image: 'alpine:3.20', state: 'exited', status: 'Exited (0) 2 days ago', health: '', created: '2026-10-01T10:00:00Z', ports: [], managed: false, system: false, removable: true, ...over,
});
const image = (over: Partial<DockerImageRow>): DockerImageRow => ({
  id: 'sha256:' + 'b'.repeat(64), tags: ['ghcr.io/jessevl/drift:2.4.0'], size: 96_000_000, created: '2026-09-01T10:00:00Z', containers: 0, apps: [], inUse: false, dangling: false, rollbackFor: [], removable: true, ...over,
});
const volume = (over: Partial<DockerVolumeRow>): DockerVolumeRow => ({
  name: 'nextcloud_data', driver: 'local', mountpoint: '/var/lib/docker/volumes/nextcloud_data/_data', created: '2026-08-01T10:00:00Z', size: 8_200_000_000, containers: [], apps: [], inUse: false, anonymous: false, removable: true, ...over,
});

function pages(): DockerPages {
  return {
    containers: {
      containers: [
        container({}),
        container({ id: 'c'.repeat(64), name: 'immich-redis-1', state: 'running', status: 'Up 3 days', removable: false, blocked: 'This container belongs to the app immich. Recreate rebuilds it; Remove app deletes the app.', managed: true, app: 'immich' }),
      ],
      counts: { total: 2, running: 1, restarting: 0, stopped: 1 },
    },
    images: { images: [image({})], counts: { total: 1, inUse: 0, unused: 1, dangling: 0, size: 96_000_000, reclaimable: 96_000_000 } },
    volumes: { volumes: [volume({})], counts: { total: 1, inUse: 0, unused: 1, size: 8_200_000_000, reclaimable: 8_200_000_000 } },
    networks: { networks: [], counts: { total: 0, inUse: 0, unused: 0 } },
  };
}

const row = { count: 1, active: 0, size: 1, reclaimable: 0 };

beforeEach(() => {
  vi.clearAllMocks();
  phone.on = false;
  const p = pages();
  api.getDockerPage.mockImplementation((kind: keyof DockerPages) => Promise.resolve(p[kind]));
  api.getDockerDF.mockResolvedValue({ images: row, containers: row, volumes: row, buildCache: { ...row, reclaimable: 900_000_000 }, total: 4 });
  api.getCoverage.mockResolvedValue({ items: [], uncovered: 0 });
  api.getContainerInspect.mockResolvedValue(null);
  api.getContainerHistory.mockResolvedValue({ range: '24h', resolution: '', step: 300, from: 0, to: 1, series: { cpu: [], mem: [] } });
  api.getImageDetail.mockResolvedValue(null);
  useDockerStore.setState({ pages: {}, df: null, errors: {}, runs: {}, busy: {} });
  const target = document.createElement('div');
  document.body.appendChild(target);
  useStageStore.setState({ panelTarget: target });
});

describe('Docker lists', () => {
  it('opens a panel from the name, and says why a removal is off', async () => {
    render(<DockerPage kind="containers" />);
    const table = await screen.findByRole('table', { name: 'Containers' });
    fireEvent.click(within(table).getByRole('button', { name: 'immich-redis-1' }));
    const panel = await screen.findByTestId('container-panel');
    expect(within(panel).getByRole('button', { name: /Remove…/ })).toBeDisabled();
    expect(panel).toHaveTextContent('belongs to the app immich');
    expect(within(panel).getByRole('button', { name: /Recreate/ })).toBeEnabled();
    expect(api.getContainerInspect).toHaveBeenCalledWith('c'.repeat(64));
  });

  it('starts a stopped container from its panel through the API', async () => {
    api.runContainerAction.mockResolvedValue({ id: 'a'.repeat(64), name: 'scratch-1', action: 'start' });
    render(<DockerPage kind="containers" />);
    fireEvent.click(await screen.findByRole('button', { name: 'scratch-1' }));
    const panel = await screen.findByTestId('container-panel');
    fireEvent.click(within(panel).getByRole('button', { name: 'Start' }));
    await waitFor(() => expect(api.runContainerAction).toHaveBeenCalledWith('a'.repeat(64), 'start'));
  });

  it('filters by search and chip', async () => {
    render(<DockerPage kind="containers" />);
    await screen.findByRole('table', { name: 'Containers' });
    fireEvent.click(screen.getByRole('button', { name: 'Running' }));
    expect(screen.queryByRole('button', { name: 'scratch-1' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'All' }));
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search containers' }), { target: { value: 'nomatch' } });
    expect(await screen.findByText('No containers match.')).toBeInTheDocument();
  });

  it('shows cards, not a table, on a phone', async () => {
    phone.on = true;
    render(<DockerPage kind="containers" />);
    const list = await screen.findByRole('list', { name: 'Containers' });
    expect(within(list).getByRole('button', { name: 'scratch-1' })).toBeInTheDocument();
    expect(within(list).getByRole('button', { name: 'scratch-1 actions' })).toBeInTheDocument();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
  });

  it('offers to clear the build cache', async () => {
    render(<DockerPage kind="images" />);
    expect(await screen.findByRole('button', { name: 'Clear build cache…' })).toBeInTheDocument();
  });
});

describe('removing a volume', () => {
  it('shows backup coverage, takes the typed name, then spends the token', async () => {
    api.confirmVolumeRemoval.mockResolvedValue({ token: 'tok-1', expires: '' });
    api.removeVolume.mockResolvedValue({ name: 'nextcloud_data', freed: 1 });
    const onDone = vi.fn();
    render(<RemoveVolumeDialog row={volume({})} coverage={{ items: [], uncovered: 0 }} onClose={() => undefined} onDone={onDone} />);
    expect(screen.getByTestId('volume-backup-note')).toHaveTextContent('Backed up: no.');
    const button = screen.getByRole('button', { name: 'Remove volume' });
    expect(button).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type nextcloud_data to confirm'), { target: { value: 'nextcloud_data' } });
    fireEvent.click(button);
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(api.confirmVolumeRemoval).toHaveBeenCalledWith('nextcloud_data', 'nextcloud_data');
    expect(api.removeVolume).toHaveBeenCalledWith('nextcloud_data', 'tok-1');
  });

  it('shows the server’s refusal and stays open', async () => {
    api.confirmVolumeRemoval.mockRejectedValue(Object.assign(new Error('x'), { status: 409 }));
    const onDone = vi.fn();
    render(<RemoveVolumeDialog row={volume({})} coverage={null} onClose={() => undefined} onDone={onDone} />);
    fireEvent.change(screen.getByLabelText('Type nextcloud_data to confirm'), { target: { value: 'nextcloud_data' } });
    fireEvent.click(screen.getByRole('button', { name: 'Remove volume' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(onDone).not.toHaveBeenCalled();
    expect(api.removeVolume).not.toHaveBeenCalled();
  });
});

describe('removing an image', () => {
  it('warns when an app can roll back to it', () => {
    render(<RemoveImageDialog row={image({ rollbackFor: ['drift'] })} onClose={() => undefined} onDone={() => undefined} />);
    expect(screen.getByRole('dialog')).toHaveTextContent('can be rolled back to this image');
    expect(screen.getByRole('dialog')).toHaveTextContent('drift');
  });
});

describe('Clean up', () => {
  it('prunes volumes only after the words, with the reviewed names, and reports what was skipped', async () => {
    api.getPrunable.mockResolvedValue({ items: [{ id: 'nextcloud_data', name: 'nextcloud_data', size: 8_200_000_000, detail: 'unused' }], size: 8_200_000_000, kept: [{ name: 'immich_x', reason: 'Belongs to immich.' }] });
    api.confirmVolumePrune.mockResolvedValue({ token: 'tok-2', expires: '' });
    api.pruneVolumes.mockResolvedValue({ removed: [], skipped: [{ name: 'nextcloud_data', reason: 'No longer unused.' }], freed: 0 });
    const onDone = vi.fn();
    render(<PruneFlow kind="volumes" onClose={() => undefined} onDone={onDone} />);
    expect(await screen.findByText('nextcloud_data')).toBeInTheDocument();
    const button = screen.getByRole('button', { name: 'Remove volumes' });
    expect(button).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type delete volumes to confirm'), { target: { value: 'delete volumes' } });
    await act(async () => fireEvent.click(button));
    await waitFor(() => expect(api.pruneVolumes).toHaveBeenCalledWith(['nextcloud_data'], 'tok-2'));
    expect(api.confirmVolumePrune).toHaveBeenCalledWith('delete volumes');
    const result = await screen.findByTestId('prune-result');
    expect(result).toHaveTextContent('1 item could not be removed');
    expect(result).toHaveTextContent('No longer unused.');
  });

  it('keeps the button off when there is nothing to remove', async () => {
    api.getPrunable.mockResolvedValue({ items: [], size: 0, kept: [] });
    render(<PruneFlow kind="networks" onClose={() => undefined} onDone={() => undefined} />);
    expect(await screen.findByText('Nothing to remove here.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove networks' })).toBeDisabled();
  });
});

describe('clearing the build cache', () => {
  it('shows a busy state, then closes the question and reports the freed space', async () => {
    let finish: (v: { freed: number }) => void = () => undefined;
    api.pruneBuildCache.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
    const onDone = vi.fn();
    render(<BuildCacheFlow reclaimable={900_000_000} onClose={() => undefined} onDone={onDone} />);
    fireEvent.click(screen.getByRole('button', { name: 'Clear build cache' }));
    const busy = await screen.findByRole('button', { name: 'Clearing…' });
    expect(busy).toBeDisabled();
    expect(screen.getByRole('status')).toHaveTextContent('Clearing…');
    await act(async () => finish({ freed: 840_000_000 }));
    expect(await screen.findByTestId('prune-result')).toHaveTextContent('Freed');
    expect(onDone).toHaveBeenCalled();
    expect(screen.queryByText(/This deletes the layers/)).not.toBeInTheDocument();
  });

  it('keeps the question open and says why when it fails', async () => {
    api.pruneBuildCache.mockRejectedValue(new Error('engine is down'));
    render(<BuildCacheFlow reclaimable={0} onClose={() => undefined} onDone={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: 'Clear build cache' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/could not clear the build cache|engine is down/);
    expect(screen.getByRole('button', { name: 'Clear build cache' })).toBeEnabled();
  });
});
