/**
 * @file newAppMode.ts
 * @description How New app opens: the simple single-container form for a first app, then the way the person added their last one (remembered on this device).
 * Used by: NewAppPage and the /apps/new route.
 */
import type { DraftMode } from '@/stores/composeStore';

const MODE_KEY = 'yard.newApp.mode';

/** The way the person added their last app; the simple form for a first app. */
export function rememberedMode(): DraftMode {
  try {
    return localStorage.getItem(MODE_KEY) === 'compose' ? 'compose' : 'container';
  } catch {
    return 'container';
  }
}

export function rememberMode(mode: DraftMode): void {
  try {
    localStorage.setItem(MODE_KEY, mode);
  } catch {
    // Private mode: the choice is just not remembered.
  }
}
