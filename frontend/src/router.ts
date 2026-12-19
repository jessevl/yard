/**
 * @file router.ts
 * @description Builds the app's router from the generated route tree. Tests pass a memory history to start at any path.
 * Used by: main.tsx and the routing tests.
 */
import { createRouter, type RouterHistory } from '@tanstack/react-router';
import { routeTree } from './routeTree.gen';

export function createAppRouter(history?: RouterHistory) {
  // Hover, focus and touch start load a page's code before the click, so a section answers at once.
  return createRouter({ routeTree, history, defaultPreload: 'intent', defaultPreloadDelay: 0 });
}

/**
 * Loads the code of every page that needs no parameter, one idle moment at a time, so the first visit to a section draws from the cache (no chunk fetch after the click).
 * Used by: main.tsx.
 */
export function preloadPagesWhenIdle(router: ReturnType<typeof createAppRouter>): void {
  const paths = Object.keys(router.routesByPath).filter((path) => !path.includes('$'));
  const idle = (run: () => void) => (typeof window.requestIdleCallback === 'function' ? window.requestIdleCallback(run, { timeout: 1500 }) : window.setTimeout(run, 200));
  const next = () => {
    const path = paths.shift();
    if (!path) return;
    void router.preloadRoute({ to: path as never }).catch(() => undefined).finally(() => idle(next));
  };
  idle(next);
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}
