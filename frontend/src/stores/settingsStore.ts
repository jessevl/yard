/**
 * @file settingsStore.ts
 * @description Settings kept on this device: the theme (follow the system, or light or dark). Persisted under `yard-settings`.
 * Based on drift@62684fe:frontend/src/stores/settingsStore.ts (Yard has no density or pane settings yet).
 * Used by: ThemeInitializer, the account menu and the phone's More sheet.
 */
import { create } from 'zustand';
import { persist } from 'zustand/middleware';

export type Theme = 'system' | 'light' | 'dark';

interface SettingsState {
  theme: Theme;
  setTheme: (theme: Theme) => void;
}

export const useSettingsStore = create<SettingsState>()(
  persist(
    (set) => ({
      theme: 'system',
      setTheme: (theme) => set({ theme }),
    }),
    { name: 'yard-settings', version: 1 },
  ),
);
