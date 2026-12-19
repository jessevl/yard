/**
 * @file accessStore.ts
 * @description The access matrix: the installed suite apps with their role words, and each person's role per app. A change shows at once (optimistic), is saved to the server in the background (which pushes it to the app), and is put back with the server's message when it fails. The last change can be undone.
 * Used by: the People screen (Access view and the person's panel).
 */
import { create } from 'zustand';
import { getAccess, putAccess, requestErrorMessage, type AccessApp, type AccessCell, type AccessPerson, type AppChoice, type AppRole } from '@/api';

/** What the last change replaced, to undo it. */
interface UndoStep {
  person: string;
  name: string;
  before: Record<string, AppChoice>;
}

interface AccessState {
  apps: AccessApp[];
  people: Record<string, AccessPerson>;
  loaded: boolean;
  error: string | null;
  undoStep: UndoStep | null;
  load: () => Promise<void>;
  /** Sets roles of a person. `name` is for the undo label. */
  change: (person: string, changes: Record<string, AppChoice>, name: string, remember?: boolean) => Promise<void>;
  undo: () => Promise<void>;
  clearError: () => void;
}

const choiceOf = (role: AppRole): AppChoice => (role === 'admin' || role === 'member' ? role : 'none');
const roleOf = (choice: AppChoice): AppRole => (choice === 'none' ? '' : choice);

export const useAccessStore = create<AccessState>()((set, get) => ({
  apps: [],
  people: {},
  loaded: false,
  error: null,
  undoStep: null,

  clearError: () => set({ error: null }),

  load: async () => {
    try {
      const access = await getAccess();
      set({ apps: access.apps, people: Object.fromEntries(access.people.map((p) => [p.id, p])), loaded: true, error: null });
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read who has which app.') });
    }
  },

  change: async (person, changes, name, remember = true) => {
    const row = get().people[person];
    if (!row || row.owner) return;
    const before: Record<string, AppChoice> = {};
    const next: Record<string, AccessCell> = { ...row.apps };
    for (const [app, choice] of Object.entries(changes)) {
      const cell = row.apps[app];
      if (!cell || choiceOf(cell.role) === choice) continue;
      before[app] = choiceOf(cell.role);
      next[app] = { role: roleOf(choice), state: 'pending' };
    }
    if (Object.keys(before).length === 0) return;
    const send = Object.fromEntries(Object.keys(before).map((app) => [app, changes[app] as AppChoice]));
    // The screen answers first; the save follows.
    set({ people: { ...get().people, [person]: { ...row, apps: next } }, undoStep: remember ? { person, name, before } : get().undoStep, error: null });
    try {
      const saved = await putAccess(person, send);
      const current = get().people[person];
      set({ people: { ...get().people, [person]: { ...(current ?? saved), apps: { ...(current?.apps ?? {}), ...saved.apps } } } });
    } catch (error) {
      set({ people: { ...get().people, [person]: row }, undoStep: remember ? null : get().undoStep, error: requestErrorMessage(error, 'Yard could not save that change.') });
    }
  },

  undo: async () => {
    const step = get().undoStep;
    if (!step) return;
    set({ undoStep: null });
    await get().change(step.person, step.before, step.name, false);
  },
}));
