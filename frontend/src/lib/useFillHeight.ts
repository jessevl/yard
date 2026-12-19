/**
 * @file useFillHeight.ts
 * @description Makes an element as tall as the room left below it in the stage: from its top to the bottom of the nearest scrolling ancestor (the stage), less a margin, never under a minimum. For a log or a terminal that should use the screen instead of sitting in a fixed box with empty page under it. Measured from the content's own coordinates, so scrolling the stage does not change it.
 * Used by: the app's Logs view.
 */
import { useLayoutEffect, type RefObject } from 'react';

function scroller(el: HTMLElement): HTMLElement | null {
  for (let p = el.parentElement; p; p = p.parentElement) {
    const overflow = getComputedStyle(p).overflowY;
    if (overflow === 'auto' || overflow === 'scroll') return p;
  }
  return null;
}

export function useFillHeight(ref: RefObject<HTMLElement | null>, active: boolean, min = 240, margin = 16): void {
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !active) return;
    const host = scroller(el);
    const fit = () => {
      const bottom = host ? host.clientHeight : window.innerHeight;
      const top = host ? el.getBoundingClientRect().top - host.getBoundingClientRect().top + host.scrollTop : el.getBoundingClientRect().top + window.scrollY;
      el.style.height = `${Math.max(min, Math.round(bottom - top - margin))}px`;
    };
    fit();
    const observer = new ResizeObserver(fit);
    observer.observe(host ?? document.documentElement);
    if (el.parentElement) observer.observe(el.parentElement.firstElementChild ?? el.parentElement);
    window.addEventListener('resize', fit);
    return () => {
      observer.disconnect();
      window.removeEventListener('resize', fit);
    };
  }, [ref, active, min, margin]);
}
