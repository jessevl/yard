/**
 * @file useAppSelection.ts
 * @description The Apps list's multi-select: the chosen slugs, a click on a box toggles one (on a phone a long press chooses the first and a tap adds or removes), Esc leaves the selection, a shift-click chooses the range from the last box clicked, and "select all" chooses every app in view. Choices that leave the view (a filter or search changed) do not count, so the bulk bar never acts on an app that is not on screen.
 * Used by: AppsPage.
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

export interface AppSelection {
  selected: ReadonlySet<string>;
  /** `order` is the slugs as drawn, for the shift range. */
  toggle: (slug: string, order: readonly string[], range: boolean) => void;
  setAll: (slugs: readonly string[], on: boolean) => void;
  clear: () => void;
}

export function useAppSelection(visible: readonly string[]): AppSelection {
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const anchor = useRef<string | null>(null);
  const key = visible.join('\n');
  // What counts is what is on screen: a ticked app a filter hides is not ticked.
  const selected = useMemo(() => {
    const here = new Set(key ? key.split('\n') : []);
    return new Set([...chosen].filter((slug) => here.has(slug)));
  }, [chosen, key]);

  const toggle = useCallback((slug: string, order: readonly string[], range: boolean) => {
    // Read now: the updater below runs later, after the anchor has moved.
    const last = anchor.current;
    setChosen((now) => {
      const next = new Set(now);
      const from = last ? order.indexOf(last) : -1;
      const to = order.indexOf(slug);
      if (range && from >= 0 && to >= 0) {
        // The range takes the state the clicked box is going to.
        const on = !now.has(slug);
        for (const s of order.slice(Math.min(from, to), Math.max(from, to) + 1)) {
          if (on) next.add(s);
          else next.delete(s);
        }
      } else if (next.has(slug)) next.delete(slug);
      else next.add(slug);
      return next;
    });
    anchor.current = slug;
  }, []);
  const setAll = useCallback((slugs: readonly string[], on: boolean) => setChosen(on ? new Set(slugs) : new Set()), []);
  const clear = useCallback(() => setChosen(new Set()), []);
  // Esc leaves the selection, unless a dialog or a text field has the key.
  const any = selected.size > 0;
  useEffect(() => {
    if (!any) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      const target = event.target instanceof HTMLElement ? event.target : null;
      if (target?.closest('input[type="search"], input[type="text"], textarea')) return;
      if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
      clear();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [any, clear]);
  return { selected, toggle, setAll, clear };
}
