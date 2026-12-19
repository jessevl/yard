/**
 * @file useSelectedRow.ts
 * @description The "click a row, a side panel opens, the URL keeps the selection" pattern. The selected row's id lives in the page's `?open=<id>` search param, so a panel is linkable (an app can link to /docker/containers?open=<id> without importing the Docker feature) and survives a reload. `select` writes the param (a history entry per selection, so Back closes the panel) and opens the side panel; `clear` removes it. The param is read raw from the URL, so ids that look like numbers (a container id of digits) stay strings. Closing the side panel from its own toggle, or the phone sheet's close button, clears the selection too, and a page loaded with `?open=` opens the panel.
 * Without a router above it (a page rendered alone in a test) the selection is kept in component state instead.
 * Used by: every page whose rows open a side panel.
 *
 * Example:
 *   const { id, select, clear } = useSelectedRow();
 *   const current = items.find((item) => item.id === id);
 *   <Row selected={item.id === id} onOpen={() => select(item.id)}>…</Row>
 *   {current ? <PanelContent title={current.name}><ItemPanel item={current} onGone={clear} /></PanelContent> : null}
 * Pass another param name when a page needs two independent selections: `useSelectedRow('share')`.
 */
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useRouter } from '@tanstack/react-router';
import { useUIStore } from '@/stores/uiStore';

export interface SelectedRow {
  /** The id in the URL, or null. Not checked against the list: a stale id simply finds no row. */
  id: string | null;
  select: (id: string) => void;
  clear: () => void;
}

const NO_SUBSCRIPTION = () => () => undefined;

export function useSelectedRow(param = 'open'): SelectedRow {
  const router = useRouter({ warn: false }) as ReturnType<typeof useRouter> | null | undefined;
  const history = router?.history;
  const [local, setLocal] = useState<string | null>(null);
  const search = useSyncExternalStore(
    history ? (notify) => history.subscribe(notify) : NO_SUBSCRIPTION,
    () => history?.location.search ?? '',
    () => '',
  );
  const id = history ? new URLSearchParams(search).get(param) || null : local;
  const panelOpen = useUIStore((s) => s.sidePanelOpen);
  const setPanelOpen = useUIStore((s) => s.setSidePanelOpen);

  const write = useCallback(
    (next: string | null, replace: boolean) => {
      if (!history) {
        setLocal(next);
        return;
      }
      const { pathname, search: current, hash } = history.location;
      const params = new URLSearchParams(current);
      if (next === null) params.delete(param);
      else params.set(param, next);
      const query = params.toString();
      const url = `${pathname}${query ? `?${query}` : ''}${hash}`;
      if (replace) history.replace(url);
      else history.push(url);
    },
    [history, param],
  );

  const select = useCallback(
    (next: string) => {
      setPanelOpen(true);
      write(next, false);
    },
    [write, setPanelOpen],
  );
  const clear = useCallback(() => write(null, true), [write]);

  // A link that arrives with ?open= shows the panel.
  useEffect(() => {
    if (id) setPanelOpen(true);
  }, [id, setPanelOpen]);

  // Hiding the panel (its toggle, the phone sheet's close) drops the selection.
  const wasOpen = useRef(panelOpen);
  useEffect(() => {
    if (wasOpen.current && !panelOpen && id) clear();
    wasOpen.current = panelOpen;
  }, [panelOpen, id, clear]);

  return { id, select, clear };
}
