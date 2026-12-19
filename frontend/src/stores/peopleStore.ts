/**
 * @file peopleStore.ts
 * @description People: the list with outside-change flags, the Linux users Yard has not adopted, and which person or form the side panel shows. Changes go to the server and the list is read again, so the screen shows what the server holds. Failures throw the request error for the form that asked to show.
 * Used by: the People screen and the Sign-in and security screen.
 */
import { create } from 'zustand';
import {
  acceptChange,
  adoptPerson,
  createPerson,
  listPeople,
  removePerson,
  requestErrorMessage,
  resetAuthenticator,
  scanPeople,
  setPersonPassword,
  updatePerson,
  type Authenticator,
  type FoundUser,
  type NewPerson,
  type PeopleList,
  type Person,
  type PersonCreated,
  type PersonPatch,
  type PersonUpdated,
  type Removed,
} from '@/api';

/** What the side panel shows: nothing, a person to edit, a form for a new person, or the form to adopt a found user. */
export type PanelMode = { kind: 'none' } | { kind: 'person'; id: string } | { kind: 'add' } | { kind: 'adopt'; user: FoundUser };

interface PeopleState {
  people: Person[];
  found: FoundUser[];
  systemHidden: number;
  loaded: boolean;
  error: string | null;
  panel: PanelMode;
  /** What the last removal did, shown until dismissed (the person's panel is gone by then). */
  notice: string[] | null;
  dismissNotice: () => void;
  announce: (lines: string[]) => void;
  open: (panel: PanelMode) => void;
  load: () => Promise<void>;
  scan: () => Promise<void>;
  create: (input: NewPerson) => Promise<PersonCreated>;
  adopt: (input: NewPerson) => Promise<PersonCreated>;
  update: (id: string, patch: PersonPatch) => Promise<PersonUpdated>;
  setPassword: (id: string, password: string) => Promise<void>;
  resetAuthenticator: (id: string) => Promise<Authenticator>;
  accept: (id: string) => Promise<void>;
  remove: (id: string, confirm: string, moveHomeTo: string, apps?: Record<string, 'keep' | 'delete'>) => Promise<Removed>;
}

function applyList(list: PeopleList) {
  return { people: list.people, found: list.found, systemHidden: list.systemHidden, loaded: true, error: null };
}

export const usePeopleStore = create<PeopleState>()((set, get) => {
  const read = async (fetch: () => Promise<PeopleList>) => {
    try {
      set(applyList(await fetch()));
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read the people on this server.') });
    }
  };
  return {
    people: [],
    found: [],
    systemHidden: 0,
    loaded: false,
    error: null,
    panel: { kind: 'none' },
    notice: null,

    open: (panel) => set({ panel }),
    dismissNotice: () => set({ notice: null }),
    announce: (lines) => set({ notice: lines }),
    load: () => read(listPeople),
    scan: () => read(scanPeople),

    create: async (input) => {
      const made = await createPerson(input);
      await get().load();
      return made;
    },
    adopt: async (input) => {
      const made = await adoptPerson(input);
      await get().load();
      return made;
    },
    update: async (id, patch) => {
      const done = await updatePerson(id, patch);
      await get().load();
      return done;
    },
    setPassword: async (id, password) => {
      await setPersonPassword(id, password);
      await get().load();
    },
    resetAuthenticator: async (id) => {
      const next = await resetAuthenticator(id);
      await get().load();
      return next;
    },
    accept: async (id) => {
      await acceptChange(id);
      await get().load();
    },
    remove: async (id, confirm, moveHomeTo, apps) => {
      const done = await removePerson(id, confirm, moveHomeTo, apps);
      const who = get().people.find((p) => p.id === id)?.name ?? 'The person';
      const lines = [`${who} was removed.`, done.filesAt ? `Their files are in ${done.filesAt}.` : 'Their files stay where they are.', ...done.warnings];
      set({ panel: { kind: 'none' }, notice: lines });
      await get().load();
      return done;
    },
  };
});
