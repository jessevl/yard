/**
 * @file deployApi.test.ts
 * @description The deploy calls against a stubbed fetch: the URL, method and body of analyze, create, save, remove, adopt and the app actions, and a 422's analysis being recovered so the editor can mark lines.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { pb } from './client';
import { adoptApp, analysisOf, analyzeCompose, createApp, getCompose, removeApp, runAppAction, saveCompose } from './deployApi';

function answer(status: number, body: unknown) {
  return vi.fn().mockImplementation(async () => new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } }));
}

function lastCall(fetch: ReturnType<typeof answer>): { url: string; init: RequestInit; body: unknown } {
  const [url, init] = fetch.mock.calls[fetch.mock.calls.length - 1] as [string, RequestInit];
  return { url, init, body: init.body ? JSON.parse(String(init.body)) : undefined };
}

beforeEach(() => pb.authStore.save('tok', null));
afterEach(() => {
  pb.authStore.clear();
  vi.unstubAllGlobals();
});

describe('deploy api', () => {
  it('analyzes the text with the slug and variables', async () => {
    const fetch = answer(200, { compose: 'x', analysis: { valid: true } });
    vi.stubGlobal('fetch', fetch);
    await analyzeCompose({ compose: 'services: {}', env: [], slug: 'drift' });
    const call = lastCall(fetch);
    expect(call.url).toContain('/api/yard/apps/analyze');
    expect(call.init.method).toBe('POST');
    expect(call.body).toEqual({ compose: 'services: {}', env: [], slug: 'drift' });
  });

  it('creates an app, edits its file and reads it back', async () => {
    const created = { app: { slug: 'mealie' }, job: { id: 'j1' }, analysis: {}, generated: [] };
    const fetch = answer(202, created);
    vi.stubGlobal('fetch', fetch);
    await expect(createApp({ name: 'Mealie', compose: 'c', env: [], folders: ['/mnt/d/a'] })).resolves.toMatchObject({ job: { id: 'j1' } });
    expect(lastCall(fetch).url).toMatch(/\/api\/yard\/apps$/);

    await saveCompose('mealie', { compose: 'c2', env: [], folders: [] });
    expect(lastCall(fetch).url).toContain('/api/yard/apps/mealie/compose');
    expect(lastCall(fetch).init.method).toBe('PUT');

    await getCompose('mealie');
    expect(lastCall(fetch).init.method).toBe('GET');
  });

  it('removes with the typed slug, adopts, and runs actions', async () => {
    const fetch = answer(202, { job: { id: 'j2' }, jobId: 'j3' });
    vi.stubGlobal('fetch', fetch);
    await removeApp('mealie', { deleteData: true, confirm: 'mealie' });
    expect(lastCall(fetch).init.method).toBe('DELETE');
    expect(lastCall(fetch).body).toEqual({ deleteData: true, confirm: 'mealie' });

    await adoptApp({ project: 'nextcloud', mode: 'link' });
    expect(lastCall(fetch).url).toContain('/api/yard/apps/adopt');
    expect(lastCall(fetch).body).toEqual({ project: 'nextcloud', mode: 'link' });

    await runAppAction('immich', 'recreate');
    expect(lastCall(fetch).url).toContain('/api/yard/apps/immich/recreate');
    expect(lastCall(fetch).init.method).toBe('POST');
  });

  it('recovers the analysis from a 422 and nothing from other errors', async () => {
    vi.stubGlobal('fetch', answer(422, { status: 422, message: 'The file has errors.', analysis: { valid: false, errors: [{ code: 'invalid', message: 'bad', line: 4 }] } }));
    const error = await createApp({ compose: 'c', env: [], folders: [] }).catch((e: unknown) => e);
    expect(analysisOf(error)?.errors[0]?.line).toBe(4);

    vi.stubGlobal('fetch', answer(409, { status: 409, message: 'Taken.' }));
    const taken = await createApp({ compose: 'c', env: [], folders: [] }).catch((e: unknown) => e);
    expect(analysisOf(taken)).toBeNull();
  });
});
