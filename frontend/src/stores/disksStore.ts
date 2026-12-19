/**
 * @file disksStore.ts
 * @description The disks Yard sees: the list with its summary, kept current by the `disks` topic, and the actions on a disk (mount, eject, ignore, tests, setup). Setting up a disk starts a job whose id the screen follows. Each action reloads the list and says in words what went wrong.
 * Used by: the Disks screen, the Storage pane's counts and the Overview's Disks card.
 */
import { create } from 'zustand';
import { useStorageMapStore } from './storageMapStore';
import {
  ejectDisk,
  forgetDisk,
  ignoreDisk,
  installSmartmontools,
  listDisks,
  mountDisk,
  refreshDisks,
  requestErrorMessage,
  requestEraseToken,
  setDiskUse,
  setupDisk,
  startSelfTest,
  type Disk,
  type DiskPurpose,
  type DiskList,
  type SetupRequest,
} from '@/api';

interface DisksState {
  list: DiskList | null;
  error: string | null;
  /** The last action's failure, shown beside the disk; cleared by the next action. */
  actionError: string | null;
  /** A refusal of a change of use, in the API's words, by disk serial; cleared by the next try. */
  useErrors: Record<string, string>;
  /** What a change of use did to where apps live (the Apps bind), in the API's words, by disk serial. */
  useNotes: Record<string, string>;
  /** Changes what a disk is for; on a refusal (the apps that keep files there, or no use at all) says why beside the disk. */
  setUse: (serial: string, use: DiskPurpose[]) => Promise<boolean>;
  load: () => Promise<void>;
  /** Re-reads the host and SMART now. */
  rescan: () => Promise<void>;
  apply: (message: { disks: Disk[]; summary: DiskList['summary'] }) => void;
  mount: (serial: string) => Promise<boolean>;
  eject: (serial: string) => Promise<boolean>;
  forget: (serial: string) => Promise<boolean>;
  ignore: (serial: string, ignore: boolean) => Promise<boolean>;
  test: (serial: string, kind: 'short' | 'long') => Promise<boolean>;
  /** Asks for the erase token, then starts the setup; resolves to the job id. Throws the request error for the dialog. */
  setup: (serial: string, request: SetupRequest, typed: string) => Promise<string>;
  installSmart: () => Promise<string | null>;
}

export const useDisksStore = create<DisksState>()((set, get) => {
  const act = async (what: string, run: () => Promise<unknown>): Promise<boolean> => {
    set({ actionError: null });
    try {
      await run();
      await get().load();
      return true;
    } catch (error) {
      set({ actionError: requestErrorMessage(error, `Yard could not ${what}.`) });
      return false;
    }
  };
  return {
    list: null,
    error: null,
    actionError: null,
    useErrors: {},
    useNotes: {},

    setUse: async (serial, use) => {
      set((s) => ({ useErrors: { ...s.useErrors, [serial]: '' }, useNotes: { ...s.useNotes, [serial]: '' } }));
      try {
        const answer = await setDiskUse(serial, use);
        const note = answer?.note ?? '';
        if (note) set((s) => ({ useNotes: { ...s.useNotes, [serial]: note } }));
        await Promise.all([get().load(), useStorageMapStore.getState().load()]);
        return true;
      } catch (error) {
        set((s) => ({ useErrors: { ...s.useErrors, [serial]: requestErrorMessage(error, 'Yard could not change what this disk is for.') } }));
        return false;
      }
    },

    load: async () => {
      try {
        set({ list: await listDisks(), error: null });
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not read the disks.') });
      }
    },

    rescan: async () => {
      try {
        set({ list: await refreshDisks(), error: null });
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not read the disks.') });
      }
    },

    apply: (message) => {
      if (!message?.disks) return;
      set((s) => ({ list: { smartMissing: false, checkedAt: '', ...s.list, disks: message.disks, summary: message.summary } }));
    },

    mount: (serial) => act('mount the disk', () => mountDisk(serial)),
    eject: (serial) => act('eject the disk', () => ejectDisk(serial)),
    forget: (serial) => act('forget the disk', () => forgetDisk(serial)),
    ignore: (serial, ignore) => act('change the disk', () => ignoreDisk(serial, ignore)),
    test: (serial, kind) => act('start the test', () => startSelfTest(serial, kind)),

    setup: async (serial, request, typed) => {
      const full = { ...request };
      if (request.mode === 'format') full.confirm = (await requestEraseToken(serial, typed)).token;
      const started = await setupDisk(serial, full);
      void get().load();
      return started.jobId;
    },

    installSmart: async () => {
      set({ actionError: null });
      try {
        return (await installSmartmontools()).jobId;
      } catch (error) {
        set({ actionError: requestErrorMessage(error, 'Yard could not start the install.') });
        return null;
      }
    },
  };
});
