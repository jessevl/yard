/**
 * @file appDialogs.test.tsx
 * @description The app dialogs and actions: removing an app keeps data by default and needs the slug typed before data is deleted (and sends exactly that), Escape closes a dialog, adoption sends the chosen mode and shows the server's refusal as it is, the action buttons follow the app's state and start the right job.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App } from '@/api';
import { useJobsStore } from '@/stores/jobsStore';
import { AdoptDialog } from './AdoptDialog';
import { AppActions } from './AppActions';
import { RemoveAppDialog } from './RemoveAppDialog';

const push = vi.hoisted(() => vi.fn());
const api = vi.hoisted(() => ({
  removeApp: vi.fn(),
  adoptApp: vi.fn(),
  runAppAction: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));

vi.mock('@tanstack/react-router', async (importOriginal) => ({ ...(await importOriginal<typeof import('@tanstack/react-router')>()), useRouter: () => ({ history: { push } }) }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function app(patch: Partial<App> = {}): App {
  return {
    slug: 'immich',
    name: 'Immich',
    managed: true,
    kind: 'compose',
    adoptable: false,
    state: 'running',
    containers: [{ id: 'c1', name: 'immich-1', service: 'server', image: 'i', condition: 'running', state: 'running', status: '', health: '', exitCode: 0, oomKilled: false, restartCount: 0, created: '', ports: [], usage: null }],
    healthy: 1,
    usage: null,
    version: '1',
    image: 'i',
    hostNetwork: false,
    gpu: false,
    icon: { initials: 'Im', hue: 'blue' },
    ...patch,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  useJobsStore.setState({ jobs: {}, actions: {} });
  api.getJob.mockResolvedValue({ id: 'j1', kind: 'app.remove', resource: 'app:immich', status: 'running', progress: 10, message: 'Stopping containers', actor: '', error: '', created: '', started: '', finished: '' });
});

describe('RemoveAppDialog', () => {
  it('removes and keeps the data by default, without a typed word', async () => {
    api.removeApp.mockResolvedValue({ job: { id: 'j1' } });
    render(<RemoveAppDialog slug="immich" name="Immich" linked={false} onClose={() => undefined} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Remove the app' }));
    await waitFor(() => expect(api.removeApp).toHaveBeenCalledWith('immich', { deleteData: false, confirm: '' }));
    expect(await screen.findByTestId('job-summary')).toHaveTextContent('Removing Immich');
  });

  it('says what happened to the data once the job is done, with a way back to Apps', async () => {
    api.removeApp.mockResolvedValue({ job: { id: 'j1' } });
    useJobsStore.setState({ jobs: { j1: { id: 'j1', status: 'succeeded', progress: 100, message: '' } as never }, actions: {} });
    render(<RemoveAppDialog slug="mealie" name="Mealie" linked={false} onClose={() => undefined} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Remove the app' }));
    expect(await screen.findByTestId('job-summary')).toHaveTextContent('Mealie is removed. Its Files and App data are still on this server.');
    fireEvent.click(screen.getByRole('button', { name: 'Back to Apps' }));
    expect(push).toHaveBeenCalledWith('/apps');
  });

  it('says the data was deleted when it was', async () => {
    api.removeApp.mockResolvedValue({ job: { id: 'j1' } });
    useJobsStore.setState({ jobs: { j1: { id: 'j1', status: 'succeeded', progress: 100, message: '' } as never }, actions: {} });
    render(<RemoveAppDialog slug="mealie" name="Mealie" linked={false} onClose={() => undefined} />);
    fireEvent.click(await screen.findByLabelText(/Also delete its data/));
    fireEvent.change(screen.getByLabelText('Type mealie to confirm'), { target: { value: 'mealie' } });
    fireEvent.click(screen.getByRole('button', { name: 'Delete the app and its data' }));
    expect(await screen.findByTestId('job-summary')).toHaveTextContent('Mealie is removed. Its data was deleted.');
  });

  it('keeps the delete button off until the slug is typed, then sends it', async () => {
    api.removeApp.mockResolvedValue({ job: { id: 'j1' } });
    render(<RemoveAppDialog slug="immich" name="Immich" linked={false} onClose={() => undefined} />);
    fireEvent.click(await screen.findByLabelText(/Also delete its data/));
    const button = screen.getByRole('button', { name: 'Delete the app and its data' });
    expect(button).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type immich to confirm'), { target: { value: 'immic' } });
    expect(button).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type immich to confirm'), { target: { value: 'immich' } });
    expect(button).toBeEnabled();
    fireEvent.click(button);
    await waitFor(() => expect(api.removeApp).toHaveBeenCalledWith('immich', { deleteData: true, confirm: 'immich' }));
  });

  it('shows the server reason when the request is refused, and closes on Escape', async () => {
    api.removeApp.mockRejectedValue(new ClientResponseError({ status: 409, response: { status: 409, message: 'Another job is running on this app.' } }));
    const onClose = vi.fn();
    render(<RemoveAppDialog slug="immich" name="Immich" linked={false} onClose={onClose} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Remove the app' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Another job is running on this app.');
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onClose).toHaveBeenCalled();
  });
});

describe('AdoptDialog', () => {
  it('adopts with the chosen mode', async () => {
    api.adoptApp.mockResolvedValue({ app: { slug: 'nextcloud' }, analysis: {} });
    const onAdopted = vi.fn();
    render(<AdoptDialog app={app({ slug: 'nextcloud', name: 'Nextcloud', project: 'nextcloud', workingDir: '/srv/yard/data/nc', managed: false, adoptable: true })} onClose={() => undefined} onAdopted={onAdopted} />);
    fireEvent.click(await screen.findByLabelText(/^Link/));
    fireEvent.click(screen.getByRole('button', { name: 'Adopt' }));
    await waitFor(() => expect(onAdopted).toHaveBeenCalledWith('nextcloud'));
    expect(api.adoptApp).toHaveBeenCalledWith({ project: 'nextcloud', mode: 'link' });
  });

  it('shows why the server refused', async () => {
    api.adoptApp.mockRejectedValue(new ClientResponseError({ status: 422, response: { status: 422, message: 'This project keeps data next to its file. Use link.' } }));
    render(<AdoptDialog app={app({ managed: false, adoptable: true, project: 'immich' })} onClose={() => undefined} onAdopted={() => undefined} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Adopt' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Use link.');
  });
});

describe('AppActions', () => {
  it('offers Restart and Stop for a running app, and starts the job', async () => {
    api.runAppAction.mockResolvedValue({ jobId: 'j1', kind: 'app.stop', resource: 'app:immich' });
    render(<AppActions app={app()} onShell={() => undefined} onRemove={() => undefined} />);
    expect(screen.queryByRole('button', { name: /^Start/ })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Stop/ }));
    await waitFor(() => expect(api.runAppAction).toHaveBeenCalledWith('immich', 'stop'));
    expect(await screen.findByTestId('job-summary')).toHaveTextContent('Stopping Immich');
    // While the job runs the buttons are off.
    expect(screen.getByRole('button', { name: /Restart/ })).toBeDisabled();
  });

  it('offers Start for a stopped app and no Recreate for an unmanaged one', () => {
    const stopped = app({ state: 'stopped', managed: false, containers: app().containers.map((c) => ({ ...c, condition: 'stopped' as const, state: 'exited' })) });
    render(<AppActions app={stopped} onShell={() => undefined} onRemove={() => undefined} />);
    expect(screen.getByRole('button', { name: /Start/ })).toBeEnabled();
    expect(screen.queryByRole('button', { name: /Recreate/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Remove/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Shell/ })).toBeDisabled();
  });

  it('uses the shared Remove… button, as a container panel does, for an app Yard manages', () => {
    const onRemove = vi.fn();
    render(<AppActions app={app()} onShell={() => undefined} onRemove={onRemove} />);
    fireEvent.click(screen.getByRole('button', { name: 'Remove…' }));
    expect(onRemove).toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Remove app' })).not.toBeInTheDocument();
  });

  it('keeps a failed request on screen with the reason until dismissed', async () => {
    api.runAppAction.mockRejectedValue(new ClientResponseError({ status: 409, response: { status: 409, message: 'Adopt this app first.' } }));
    render(<AppActions app={app()} onShell={() => undefined} onRemove={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: /Recreate/ }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Adopt this app first.');
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });
});
