/**
 * @file unsaved.ts
 * @description Typed text not saved yet asks before a settings page is left: a small store of the open fields whose text changed, and Frameer's settings kit hook bound to it (`useUnsavedText(key, dirty)`), which the kit's TextRow and Yard's own opened rows call. UnsavedTextGuard asks while any field holds unsaved text.
 * Based on reel@777b423:frontend/src/components/settings/unsaved.ts
 * Used by: UnsavedTextGuard, SettingsPage and the settings pages' rows.
 */
import { create } from 'zustand';
import { createUnsavedText } from '@frameer/settings';

interface UnsavedState {
  dirty: Record<string, boolean>;
  setDirty: (key: string, dirty: boolean) => void;
  clearDirty: (key: string) => void;
}

export const useUnsavedStore = create<UnsavedState>((set) => ({
  dirty: {},
  setDirty: (key, dirty) => set((s) => (s.dirty[key] === dirty ? s : { dirty: { ...s.dirty, [key]: dirty } })),
  clearDirty: (key) =>
    set((s) => {
      if (!(key in s.dirty)) return s;
      const dirty = { ...s.dirty };
      delete dirty[key];
      return { dirty };
    }),
}));

/** Whether any field holds typed text not saved yet. */
export const anyUnsavedText = (): boolean => Object.values(useUnsavedStore.getState().dirty).some(Boolean);

/** The hook the kit's text rows call: holds the guard while `dirty`. */
export const useUnsavedText = createUnsavedText(() => useUnsavedStore.getState());
