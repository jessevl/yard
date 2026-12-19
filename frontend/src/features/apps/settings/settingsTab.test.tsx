/**
 * @file settingsTab.test.tsx
 * @description The Settings tab against a mocked server: it lists each container's settings read from the compose draft, never shows a secret's value, sends a change for the field that was edited (restart, a new port, a replaced secret) and puts the answer in the shared draft, and an app Yard did not start is told to adopt first.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Analysis, App, ServiceSettings, SettingsResult } from '@/api';
import { useComposeStore } from '@/stores/composeStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { SettingsTab } from './SettingsTab';

const api = vi.hoisted(() => ({
  getCompose: vi.fn(),
  applySettings: vi.fn(),
  analyzeCompose: vi.fn(),
  getUpdateState: vi.fn(),
  getJob: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const FILE = 'services:\n  web:\n    image: example/web:1\n';

function service(patch: Partial<ServiceSettings> = {}): ServiceSettings {
  return {
    name: 'web',
    image: 'example/web:1',
    restart: 'always',
    memLimit: '',
    cpus: '',
    ports: [{ host: '8080', container: '80', proto: 'tcp' }],
    folders: [],
    devices: [],
    labels: [],
    env: [
      { name: 'TZ', value: 'UTC', secret: false, masked: false },
      { name: 'API_TOKEN', value: '', secret: true, masked: true },
    ],
    gpu: false,
    locked: 0,
    ...patch,
  };
}

function analysis(): Analysis {
  return { valid: true, services: [], ports: [], webPort: null, folders: [], volumes: [], variables: [], warnings: [], errors: [] } as unknown as Analysis;
}

function app(patch: Partial<App> = {}): App {
  return { slug: 'immich', name: 'Immich', managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [], healthy: 0, usage: null, version: '1', image: 'i', hostNetwork: false, gpu: false, icon: { initials: 'Im', hue: 'blue' }, source: 'compose', ...patch };
}

beforeEach(() => {
  vi.clearAllMocks();
  useComposeStore.getState().reset();
  useUpdatesStore.setState({ states: {} });
  api.getCompose.mockResolvedValue({ app: { name: 'Immich' }, compose: FILE, env: [], analysis: analysis() });
  api.analyzeCompose.mockResolvedValue({ analysis: analysis(), compose: FILE });
  api.getUpdateState.mockResolvedValue({ slug: 'immich', policy: 'ask', checkedAt: null, available: false, images: [] });
  api.applySettings.mockImplementation((compose: string, changes: unknown[] = []): Promise<SettingsResult> => Promise.resolve({ compose: changes.length ? `${compose}# changed\n` : compose, services: [service()], variables: [] }));
});

describe('SettingsTab', () => {
  it('lists the container settings and never a secret value', async () => {
    render(<SettingsTab app={app()} />);
    const ports = await screen.findByTestId('ports-web');
    expect(within(ports).getByLabelText('web published port 1')).toHaveValue('8080');
    const env = screen.getByTestId('env-web');
    expect(within(env).getByText('API_TOKEN')).toBeInTheDocument();
    expect(within(env).getByText(/The value is never shown/)).toBeInTheDocument();
    expect(within(env).getByRole('button', { name: 'Replace API_TOKEN of web' })).toBeInTheDocument();
  });

  it('sends the restart change and keeps the new text in the shared draft', async () => {
    render(<SettingsTab app={app()} />);
    fireEvent.change(await screen.findByLabelText('Restart'), { target: { value: 'unless-stopped' } });
    await waitFor(() => expect(api.applySettings).toHaveBeenCalledWith(FILE, [{ service: 'web', restart: 'unless-stopped' }]));
    await waitFor(() => expect(useComposeStore.getState().compose).toBe(`${FILE}# changed\n`));
    expect(screen.getByRole('button', { name: /Save and redeploy/ })).toBeEnabled();
  });

  it('sends a new port when its row loses focus', async () => {
    render(<SettingsTab app={app()} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Add a port' }));
    fireEvent.change(screen.getByLabelText('web container port 2'), { target: { value: '443' } });
    fireEvent.blur(screen.getByLabelText('web container port 2'));
    await waitFor(() => expect(api.applySettings).toHaveBeenCalledWith(FILE, [{ service: 'web', ports: [{ host: '8080', container: '80', proto: 'tcp', ip: undefined }, { container: '443', proto: 'tcp', host: undefined, ip: undefined }] }]));
  });

  it('replaces a secret by sending the typed value once and hands the variable to the draft', async () => {
    api.applySettings.mockImplementation((compose: string, changes: unknown[] = []): Promise<SettingsResult> =>
      Promise.resolve({ compose, services: [service()], variables: changes.length ? [{ name: 'API_TOKEN', value: 'fresh-secret' }] : [] }),
    );
    render(<SettingsTab app={app()} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Replace API_TOKEN of web' }));
    const input = screen.getByLabelText('web API_TOKEN value');
    fireEvent.change(input, { target: { value: 'fresh-secret' } });
    fireEvent.blur(input);
    await waitFor(() => expect(useComposeStore.getState().edits.API_TOKEN).toEqual({ value: 'fresh-secret', generate: false }));
    const [, changes] = api.applySettings.mock.calls.at(-1) as [string, { env: unknown[] }[]];
    expect(changes[0]?.env).toEqual([{ name: 'TZ', value: 'UTC' }, { name: 'API_TOKEN', value: 'fresh-secret' }]);
  });

  it('asks to adopt an app Yard did not start', () => {
    render(<SettingsTab app={app({ managed: false })} />);
    expect(screen.getByText('Adopt Immich to use its settings here')).toBeInTheDocument();
    expect(api.getCompose).not.toHaveBeenCalled();
  });
});
