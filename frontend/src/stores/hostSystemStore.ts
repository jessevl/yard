/**
 * @file hostSystemStore.ts
 * @description The Host pages that read and change the server itself (docs/api/host.md): system settings, hardware, services with their restart, and power with the scheduled restart. Each part loads on its own so a page reads only what it shows; a failed save keeps the form and says why.
 * Used by: the Time and language, Hardware, Services and Power pages.
 */
import { create } from 'zustand';
import { getHostHardware, getHostPower, getHostSystem, listHostServices, requestErrorMessage, restartHostService, saveHostSystem, savePowerSchedule, type HostHardware, type HostPower, type HostService, type HostSystem, type HostSystemPatch, type PowerSchedule } from '@/api';

interface HostSystemState {
  system: HostSystem | null;
  hardware: HostHardware | null;
  services: HostService[] | null;
  power: HostPower | null;
  error: string | null;
  /** The last save's problem, shown next to the form. */
  saveError: string | null;
  loadSystem: () => Promise<void>;
  saveSystem: (patch: HostSystemPatch) => Promise<boolean>;
  loadHardware: () => Promise<void>;
  loadServices: () => Promise<void>;
  /** Restarts one unit; resolves with the problem in words, or null. */
  restartService: (unit: string, confirm: boolean) => Promise<string | null>;
  loadPower: () => Promise<void>;
  saveSchedule: (schedule: Pick<PowerSchedule, 'enabled' | 'time' | 'days'>) => Promise<boolean>;
}

export const useHostSystemStore = create<HostSystemState>()((set) => ({
  system: null,
  hardware: null,
  services: null,
  power: null,
  error: null,
  saveError: null,

  loadSystem: async () => {
    try {
      set({ system: await getHostSystem(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the system settings.') });
    }
  },

  saveSystem: async (patch) => {
    set({ saveError: null });
    try {
      set({ system: await saveHostSystem(patch) });
      return true;
    } catch (error) {
      set({ saveError: requestErrorMessage(error, 'Yard could not save this.') });
      return false;
    }
  },

  loadHardware: async () => {
    try {
      set({ hardware: await getHostHardware(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the hardware.') });
    }
  },

  loadServices: async () => {
    try {
      set({ services: await listHostServices(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the services.') });
    }
  },

  restartService: async (unit, confirm) => {
    try {
      const updated = await restartHostService(unit, confirm);
      set((s) => ({ services: s.services?.map((svc) => (svc.unit === unit ? { ...svc, ...updated } : svc)) ?? s.services }));
      return null;
    } catch (error) {
      return requestErrorMessage(error, 'Yard could not restart this service.');
    }
  },

  loadPower: async () => {
    try {
      set({ power: await getHostPower(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the power settings.') });
    }
  },

  saveSchedule: async (schedule) => {
    set({ saveError: null });
    try {
      set({ power: await savePowerSchedule(schedule) });
      return true;
    } catch (error) {
      set({ saveError: requestErrorMessage(error, 'Yard could not save the schedule.') });
      return false;
    }
  },
}));
