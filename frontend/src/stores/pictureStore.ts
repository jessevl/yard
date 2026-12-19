/**
 * @file pictureStore.ts
 * @description What the pictures need to know about the page around them: which app row the pointer or focus is on, so the yard can lift that bay's top container.
 * Used by: the Overview rows (set) and the yard picture (read).
 */
import { create } from 'zustand';

interface PictureState {
  hoveredApp: string | null;
  setHoveredApp: (slug: string | null) => void;
}

export const usePictureStore = create<PictureState>((set) => ({
  hoveredApp: null,
  setHoveredApp: (slug) => set({ hoveredApp: slug }),
}));
