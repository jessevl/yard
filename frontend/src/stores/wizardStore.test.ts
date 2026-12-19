/**
 * @file wizardStore.test.ts
 * @description The wizard store: progress comes from the server, an unreadable wizard never locks anyone out, and the name chosen before the account exists is applied once, kept when the host refuses it, and dropped when skipped.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useWizardStore } from './wizardStore';

const api = vi.hoisted(() => ({ getWizard: vi.fn(), patchWizard: vi.fn(), saveIdentity: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const todo = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } as const;

beforeEach(() => {
  vi.clearAllMocks();
  sessionStorage.clear();
  useWizardStore.setState({ loaded: false, unavailable: false, finished: false, steps: { ...todo }, draft: null, error: null });
  api.patchWizard.mockImplementation(async (update: { steps?: Record<string, string>; finished?: boolean }) => ({ finished: update.finished ?? false, steps: { ...todo, ...update.steps } }));
});

describe('wizardStore', () => {
  it('loads the progress from the server', async () => {
    api.getWizard.mockResolvedValue({ finished: false, steps: { ...todo, name: 'done' } });
    await useWizardStore.getState().load();
    expect(useWizardStore.getState()).toMatchObject({ loaded: true, finished: false, unavailable: false });
    expect(useWizardStore.getState().steps.name).toBe('done');
  });

  it('treats an unreadable wizard as finished so the app stays reachable', async () => {
    api.getWizard.mockRejectedValue(new Error('down'));
    await useWizardStore.getState().load();
    expect(useWizardStore.getState()).toMatchObject({ loaded: true, finished: true, unavailable: true });
  });

  it('marks a step on the server', async () => {
    await useWizardStore.getState().mark('disks', 'skipped');
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { disks: 'skipped' } });
    expect(useWizardStore.getState().steps.disks).toBe('skipped');
  });

  it('finishes and reopens', async () => {
    await useWizardStore.getState().finish();
    expect(api.patchWizard).toHaveBeenLastCalledWith({ finished: true });
    expect(useWizardStore.getState().finished).toBe(true);
    await useWizardStore.getState().reopen();
    expect(api.patchWizard).toHaveBeenLastCalledWith({ finished: false });
    expect(useWizardStore.getState().finished).toBe(false);
  });

  it('applies the draft once the account exists and then forgets it', async () => {
    api.saveIdentity.mockResolvedValue({ identity: {} });
    useWizardStore.getState().setDraft({ prettyName: 'Pear', hostname: 'pear', timezone: 'UTC' });
    expect(await useWizardStore.getState().applyDraft()).toBeNull();
    expect(api.saveIdentity).toHaveBeenCalledWith({ prettyName: 'Pear', hostname: 'pear', timezone: 'UTC' });
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { name: 'done' } });
    expect(useWizardStore.getState().draft).toBeNull();
    expect(sessionStorage.getItem('yard-setup-draft')).toBeNull();
    // Nothing left to apply.
    expect(await useWizardStore.getState().applyDraft()).toBeNull();
    expect(api.saveIdentity).toHaveBeenCalledTimes(1);
  });

  it('keeps the draft and returns the message when the host refuses it', async () => {
    api.saveIdentity.mockRejectedValue(new Error('refused'));
    useWizardStore.getState().setDraft({ prettyName: 'Pear', hostname: 'pear', timezone: 'Mars/Olympus' });
    expect(await useWizardStore.getState().applyDraft()).toMatch(/could not set the name/);
    expect(useWizardStore.getState().draft).not.toBeNull();
    expect(api.patchWizard).not.toHaveBeenCalled();
  });

  it('marks a skipped name as skipped without touching the host', async () => {
    useWizardStore.getState().setDraft({ skipped: true });
    expect(await useWizardStore.getState().applyDraft()).toBeNull();
    expect(api.saveIdentity).not.toHaveBeenCalled();
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { name: 'skipped' } });
  });
});
