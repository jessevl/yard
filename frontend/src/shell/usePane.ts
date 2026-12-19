/**
 * @file usePane.ts
 * @description Yard's `usePane`: Frameer's `usePaneFromStore` over the UI store, so the rail, the floating pane and ⌘ all read one source. Above 1100 px the pane docks unless the person collapsed it; in compact windows and when collapsed it floats over the stage, opening while the pointer rests on the rail or after ⌘.
 * Used by: AppShell.
 */
import { usePaneFromStore, type PaneState } from '@frameer/shell/usePane';
import { useUIStore } from '@/stores/uiStore';

export function usePane(): PaneState {
  return usePaneFromStore(useUIStore, {
    collapsed: 'paneCollapsed',
    open: 'compactPaneOpen',
    setOpen: 'setCompactPaneOpen',
    toggleCollapsed: 'togglePane',
    toggleOpen: 'toggleCompactPane',
    openOnHover: 'openPaneOnHover',
    closeOnLeave: 'closePaneOnLeave',
  });
}
