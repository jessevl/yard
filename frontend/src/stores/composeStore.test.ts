/**
 * @file composeStore.test.ts
 * @description The compose draft: analysis for the file and for the form, an older answer arriving late being dropped, loading an app's file with its masked secrets, and submit (what is sent, what is refused client-side, a 422 keeping the editor's marks, the sent values not kept).
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Analysis } from '@/api';
import * as api from '@/api';
import { useComposeStore } from './composeStore';

vi.mock('@/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/api')>();
  return { ...real, analyzeCompose: vi.fn(), createApp: vi.fn(), getCompose: vi.fn(), saveCompose: vi.fn() };
});

const mocked = vi.mocked(api);

function analysis(patch: Partial<Analysis> = {}): Analysis {
  return { valid: true, services: [], ports: [], folders: [], volumes: [], variables: [], warnings: [], errors: [], ...patch };
}

const withPassword = analysis({ variables: [{ name: 'DB_PASSWORD', services: ['db'], status: 'missing', secret: true, generate: true }], folders: [{ path: '/mnt/d/app', services: ['app'], targets: ['/data'], kind: 'folder', exists: false, create: true }] });

beforeEach(() => {
  vi.resetAllMocks();
  useComposeStore.getState().reset();
});

describe('analyze', () => {
  it('sends the compose text and stores what Yard found', async () => {
    mocked.analyzeCompose.mockResolvedValue({ compose: 'x', analysis: analysis({ warnings: [{ code: 'latest-tag', message: 'm', line: 3 }] }) });
    useComposeStore.getState().setCompose('services: {}');
    await useComposeStore.getState().analyze();
    expect(mocked.analyzeCompose.mock.calls[0]?.[0]).toMatchObject({ compose: 'services: {}', env: [] });
    expect(useComposeStore.getState().analysis?.warnings).toHaveLength(1);
    expect(useComposeStore.getState().dirty).toBe(false);
  });

  it('clears the analysis for an empty file without asking the server', async () => {
    useComposeStore.setState({ analysis: analysis() });
    await useComposeStore.getState().analyze();
    expect(mocked.analyzeCompose).not.toHaveBeenCalled();
    expect(useComposeStore.getState().analysis).toBeNull();
  });

  it('analyzes the single-container form and keeps the file Yard made', async () => {
    mocked.analyzeCompose.mockResolvedValue({ compose: 'services:\n  web:\n', analysis: analysis() });
    const store = useComposeStore.getState();
    store.setMode('container');
    store.setForm({ ...store.form, name: 'web', image: 'nginx:1.27' });
    await useComposeStore.getState().analyze();
    expect(mocked.analyzeCompose.mock.calls[0]?.[0]).toMatchObject({ container: { name: 'web', image: 'nginx:1.27' } });
    expect(useComposeStore.getState().formCompose).toContain('services:');
  });

  it('drops an answer for an older text', async () => {
    let first: (value: { compose: string; analysis: Analysis }) => void = () => undefined;
    mocked.analyzeCompose.mockImplementationOnce(() => new Promise((resolve) => (first = resolve)));
    mocked.analyzeCompose.mockResolvedValueOnce({ compose: 'new', analysis: analysis({ valid: false }) });
    useComposeStore.getState().setCompose('old');
    const slow = useComposeStore.getState().analyze();
    useComposeStore.getState().setCompose('new');
    await useComposeStore.getState().analyze();
    first({ compose: 'old', analysis: analysis({ valid: true }) });
    await slow;
    expect(useComposeStore.getState().analysis?.valid).toBe(false);
  });

  it('keeps an error message when the server cannot be reached', async () => {
    mocked.analyzeCompose.mockRejectedValue(new Error('offline'));
    useComposeStore.getState().setCompose('services: {}');
    await useComposeStore.getState().analyze();
    expect(useComposeStore.getState().analyzeError).toMatch(/could not check/);
    expect(useComposeStore.getState().analyzing).toBe(false);
  });
});

describe('loadApp', () => {
  it('loads the file with its masked secrets', async () => {
    mocked.getCompose.mockResolvedValue({
      app: { slug: 'drift', name: 'Drift' } as never,
      compose: 'services: {}',
      env: [{ name: 'DB_PASSWORD', value: '', secret: true, masked: true }],
      analysis: analysis(),
    });
    await useComposeStore.getState().loadApp('drift');
    const s = useComposeStore.getState();
    expect(s.slug).toBe('drift');
    expect(s.saved).toBe('services: {}');
    expect(s.base[0]).toMatchObject({ name: 'DB_PASSWORD', masked: true });
    expect(s.loading).toBe(false);
  });

  it('reports a file that cannot be read', async () => {
    mocked.getCompose.mockRejectedValue(new Error('nope'));
    await useComposeStore.getState().loadApp('ghost');
    expect(useComposeStore.getState().loadError).toMatch(/compose file/);
  });
});

describe('submit', () => {
  it('refuses while a variable has no answer', async () => {
    useComposeStore.setState({ compose: 'c', analysis: withPassword });
    expect(await useComposeStore.getState().submit()).toBeNull();
    expect(mocked.createApp).not.toHaveBeenCalled();
  });

  it('creates the app with the generated secret, the folders to create, and forgets the answers', async () => {
    mocked.createApp.mockResolvedValue({ app: { slug: 'mealie' } as never, job: { id: 'j1' }, analysis: withPassword, generated: ['DB_PASSWORD'] });
    useComposeStore.setState({ compose: 'c', name: ' Mealie ', analysis: withPassword });
    useComposeStore.getState().editVariable('DB_PASSWORD', { value: '', generate: true });
    const run = await useComposeStore.getState().submit();
    expect(run).toEqual({ slug: 'mealie', jobId: 'j1', compose: 'c' });
    expect(mocked.createApp.mock.calls[0]?.[0]).toEqual({
      name: 'Mealie',
      compose: 'c',
      env: [{ name: 'DB_PASSWORD', value: '', secret: true, generate: true, masked: false }],
      folders: ['/mnt/d/app'],
    });
    expect(useComposeStore.getState().edits).toEqual({});
  });

  it('saves an existing app instead of creating one', async () => {
    mocked.saveCompose.mockResolvedValue({ app: { slug: 'drift' } as never, job: { id: 'j2' }, analysis: analysis(), generated: [] });
    useComposeStore.setState({ slug: 'drift', compose: 'c2', analysis: analysis() });
    await useComposeStore.getState().submit();
    expect(mocked.saveCompose).toHaveBeenCalledWith('drift', { compose: 'c2', env: [], folders: [] });
    expect(mocked.createApp).not.toHaveBeenCalled();
  });

  it('shows the server reason and the marks of a 422', async () => {
    const { ClientResponseError } = await import('pocketbase');
    mocked.createApp.mockRejectedValue(new ClientResponseError({ status: 422, response: { status: 422, message: 'The file has errors.', analysis: analysis({ valid: false, errors: [{ code: 'invalid', message: 'bad', line: 4 }] }) } }));
    useComposeStore.setState({ compose: 'c', name: 'x', analysis: analysis() });
    expect(await useComposeStore.getState().submit()).toBeNull();
    const s = useComposeStore.getState();
    expect(s.submitError).toBe('The file has errors.');
    expect(s.analysis?.errors[0]?.line).toBe(4);
    expect(s.submitting).toBe(false);
  });
});
