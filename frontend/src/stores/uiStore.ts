/**
 * @file uiStore.ts
 * @description The shell's own state: whether the pane is collapsed (kept on this device), whether the floating pane is open and opened by hover, whether the phone's drawer is open, and whether the side panel shows (kept on this device).
 * Based on drift@62684fe:frontend/src/stores/uiStore.ts and navigationStore.ts (the pane, drawer and side panel parts; Drift's palette, settings and tree state are left out).
 * Used by: the app shell, the pane hook, the docked bar and the side panel.
 */
import { create } from 'zustand';
import { persist } from 'zustand/middleware';

interface UIState {
  paneCollapsed: boolean;
  compactPaneOpen: boolean;
  /** The floating pane was opened by resting the pointer on the rail, so leaving closes it. */
  compactPaneHover: boolean;
  drawerOpen: boolean;
  sidePanelOpen: boolean;

  togglePane: () => void;
  toggleCompactPane: () => void;
  setCompactPaneOpen: (open: boolean) => void;
  openPaneOnHover: () => void;
  closePaneOnLeave: () => void;
  setDrawerOpen: (open: boolean) => void;
  setSidePanelOpen: (open: boolean) => void;
  toggleSidePanel: () => void;
}

export const useUIStore = create<UIState>()(
  persist(
    (set) => ({
      paneCollapsed: false,
      compactPaneOpen: false,
      compactPaneHover: false,
      drawerOpen: false,
      sidePanelOpen: false,

      togglePane: () => set((s) => ({ paneCollapsed: !s.paneCollapsed })),
      toggleCompactPane: () => set((s) => ({ compactPaneOpen: !s.compactPaneOpen, compactPaneHover: false })),
      setCompactPaneOpen: (compactPaneOpen) => set({ compactPaneOpen, compactPaneHover: false }),
      openPaneOnHover: () => set((s) => (s.compactPaneOpen ? s : { compactPaneOpen: true, compactPaneHover: true })),
      closePaneOnLeave: () => set((s) => (s.compactPaneHover ? { compactPaneOpen: false, compactPaneHover: false } : s)),
      setDrawerOpen: (drawerOpen) => set({ drawerOpen }),
      setSidePanelOpen: (sidePanelOpen) => set({ sidePanelOpen }),
      toggleSidePanel: () => set((s) => ({ sidePanelOpen: !s.sidePanelOpen })),
    }),
    { name: 'yard-ui', version: 1, partialize: (s) => ({ paneCollapsed: s.paneCollapsed, sidePanelOpen: s.sidePanelOpen }) },
  ),
);
