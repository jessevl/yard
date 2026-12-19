/**
 * @file wizardStore.ts
 * @description Where the first-run wizard stands: which steps are done or skipped (kept by the server, so a reload or another device resumes), whether the wizard is finished, and the draft of step 1 typed before the first admin exists. The name and time zone are chosen first, but only an admin may change the host, so the answer is held in the browser tab (sessionStorage) and applied the moment the account exists.
 * Used by: the root layout's gate, the wizard screens and Host's "Set up Yard" page.
 */
import { create } from 'zustand';
import { getWizard, patchWizard, requestErrorMessage, saveIdentity, type Identity, type StepId, type StepStatus } from '@/api';

export type Draft = { skipped: true } | { skipped?: false; prettyName: string; hostname: string; timezone: string };

const DRAFT_KEY = 'yard-setup-draft';
const FILES_KEY = 'yard-setup-files-disk';

function readFilesDisk(): string | null {
  try {
    return sessionStorage.getItem(FILES_KEY);
  } catch {
    return null;
  }
}
const EMPTY_STEPS: Record<StepId, StepStatus> = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' };

function readDraft(): Draft | null {
  try {
    const raw = sessionStorage.getItem(DRAFT_KEY);
    return raw ? (JSON.parse(raw) as Draft) : null;
  } catch {
    return null;
  }
}

function writeDraft(draft: Draft | null) {
  try {
    if (draft) sessionStorage.setItem(DRAFT_KEY, JSON.stringify(draft));
    else sessionStorage.removeItem(DRAFT_KEY);
  } catch {
    // Private mode without storage: the draft lives in memory until the page is reloaded.
  }
}

interface WizardState {
  loaded: boolean;
  /** The server has no wizard (an older Yard): never block the app on it. */
  unavailable: boolean;
  finished: boolean;
  steps: Record<StepId, StepStatus>;
  draft: Draft | null;
  /** The serial of the disk the person chose for Files in the disks step: the apps step starts from it. */
  filesDisk: string | null;
  setFilesDisk: (serial: string | null) => void;
  error: string | null;
  load: () => Promise<void>;
  mark: (id: StepId, status: StepStatus) => Promise<void>;
  /** Ends the wizard for good (finished or dismissed). */
  finish: () => Promise<void>;
  /** Shows the wizard again, from Host. */
  reopen: () => Promise<void>;
  setDraft: (draft: Draft | null) => void;
  /** Applies the draft of step 1 now that an admin exists. Returns an error message, or null when there is nothing to apply or it worked. */
  applyDraft: () => Promise<string | null>;
}

export const useWizardStore = create<WizardState>()((set, get) => ({
  loaded: false,
  unavailable: false,
  finished: false,
  steps: { ...EMPTY_STEPS },
  draft: readDraft(),
  filesDisk: readFilesDisk(),
  setFilesDisk: (serial) => {
    try {
      if (serial) sessionStorage.setItem(FILES_KEY, serial);
      else sessionStorage.removeItem(FILES_KEY);
    } catch {
      // Private mode: the choice lives in memory until the page is reloaded.
    }
    set({ filesDisk: serial });
  },
  error: null,

  load: async () => {
    try {
      const state = await getWizard();
      set({ loaded: true, unavailable: false, finished: state.finished, steps: state.steps, error: null });
    } catch (error) {
      // Not being able to read the progress must not lock anyone out of the app.
      set({ loaded: true, unavailable: true, finished: true, error: requestErrorMessage(error, 'Yard could not read the setup progress.') });
    }
  },

  mark: async (id, status) => {
    set((s) => ({ steps: { ...s.steps, [id]: status } }));
    try {
      const state = await patchWizard({ steps: { [id]: status } });
      // A finish that is already underway wins over an answer that was sent before it.
      set({ steps: state.steps, finished: get().finished || state.finished, error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not save the setup progress.') });
    }
  },

  finish: async () => {
    set({ finished: true });
    try {
      await patchWizard({ finished: true });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not save the setup progress.') });
    }
  },

  reopen: async () => {
    set({ finished: false });
    try {
      const state = await patchWizard({ finished: false });
      set({ steps: state.steps });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not reopen the setup.') });
    }
  },

  setDraft: (draft) => {
    writeDraft(draft);
    set({ draft });
  },

  applyDraft: async () => {
    const draft = get().draft;
    if (!draft) return null;
    if (draft.skipped) {
      get().setDraft(null);
      await get().mark('name', 'skipped');
      return null;
    }
    const identity: Partial<Identity> = { prettyName: draft.prettyName, hostname: draft.hostname, timezone: draft.timezone };
    try {
      await saveIdentity(identity);
    } catch (error) {
      return requestErrorMessage(error, 'Yard could not set the name and time zone.');
    }
    get().setDraft(null);
    await get().mark('name', 'done');
    return null;
  },
}));
