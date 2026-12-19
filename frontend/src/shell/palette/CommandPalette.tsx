/**
 * @file CommandPalette.tsx
 * @description The command palette (Ctrl or ⌘ + K): one field over a list that filters as you type, to jump to any page of any section, to any app, or to start a common action (New app, New share, Check for updates). Arrow keys move, Enter goes, Escape closes. It draws on the first frame (the list of apps is read from the store that is already loaded; it is asked for only when nothing has loaded it) and filtering is a pure function over a few hundred strings, so keys never wait. Frameer has no generic palette yet, so this is the app's own, built from its tokens.
 * Used by: AppShell.
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Search } from '@/icons/chrome';
import { AppIcon } from '@/ui/controls';
import { useAppsStore } from '@/stores/appsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { buildItems, filterItems, type PaletteItem } from './paletteItems';

interface Props {
  onClose: () => void;
  go: (href: string) => void;
  onShortcuts: () => void;
}

export function CommandPalette({ onClose, go, onShortcuts }: Props) {
  const apps = useAppsStore((s) => s.list?.apps);
  const [query, setQuery] = useState('');
  const [at, setAt] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const opener = useRef<Element | null>(document.activeElement);
  useEffect(() => {
    if (!useAppsStore.getState().list) void useAppsStore.getState().loadList();
    input.current?.focus();
    const back = opener.current;
    return () => {
      if (back instanceof HTMLElement) back.focus();
    };
  }, []);
  const items = useMemo(() => buildItems(apps ?? []), [apps]);
  const shown = useMemo(() => filterItems(items, query), [items, query]);
  const current = Math.min(at, Math.max(0, shown.length - 1));
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [current, shown]);

  const choose = (item: PaletteItem | undefined) => {
    if (!item) return;
    onClose();
    if (item.href) go(item.href);
    else if (item.run === 'check-updates') {
      go('/updates');
      void useUpdatesStore.getState().check();
    } else if (item.run === 'shortcuts') onShortcuts();
  };

  const onKey = (event: React.KeyboardEvent) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      onClose();
    } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      setAt((current + (event.key === 'ArrowDown' ? 1 : -1) + shown.length) % Math.max(1, shown.length));
    } else if (event.key === 'Enter') {
      event.preventDefault();
      choose(shown[current]);
    }
  };

  return createPortal(
    <div className="fixed inset-0 z-[1000] flex items-start justify-center bg-[var(--scrim)] px-3 pt-[12vh]" onMouseDown={(event) => event.target === event.currentTarget && onClose()} data-testid="palette-scrim">
      <div role="dialog" aria-modal="true" aria-label="Jump to" onKeyDown={onKey} className="flex max-h-[70vh] w-full max-w-[560px] flex-col overflow-hidden rounded-[var(--radius-card)] border border-[var(--line)] bg-[var(--paper)] shadow-[var(--shadow-float)]">
        <div className="flex h-12 flex-shrink-0 items-center gap-2.5 border-b border-[var(--line)] px-4">
          <Search className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
          <input
            ref={input}
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
            aria-activedescendant={shown[current] ? `palette-${shown[current].id}` : undefined}
            aria-label="Jump to a page, an app or an action"
            placeholder="Jump to a page, an app or an action"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setAt(0);
            }}
            className="h-full min-w-0 flex-1 bg-transparent text-[14.5px] text-[var(--ink)] placeholder:text-[var(--ink-2)] focus-visible:outline-none"
          />
          <kbd className="[@media(pointer:coarse)]:hidden rounded-md border border-[var(--line-2)] px-1.5 text-[11px] text-[var(--ink-2)]">Esc</kbd>
        </div>
        <ul ref={list} id="palette-list" role="listbox" aria-label="Results" className="min-h-0 flex-1 overflow-y-auto p-1.5">
          {shown.length === 0 ? <li className="px-3 py-6 text-center text-[13px] text-[var(--ink-2)]">Nothing matches “{query}”.</li> : null}
          {shown.map((item, index) => {
            const heading = item.group !== shown[index - 1]?.group ? item.group : null;
            return (
              <li key={item.id} role="presentation">
                {heading ? <div className="px-3 pb-1 pt-2 text-[11px] font-semibold uppercase tracking-[0.06em] text-[var(--ink-2)]">{heading}</div> : null}
                <div
                  id={`palette-${item.id}`}
                  role="option"
                  aria-selected={index === current}
                  onMouseMove={() => index !== current && setAt(index)}
                  onClick={() => choose(item)}
                  className={`flex h-9 cursor-pointer items-center gap-2 rounded-[var(--radius-tree)] px-3 text-[13.5px] text-[var(--ink)] ${index === current ? 'bg-[var(--hover)]' : ''}`}
                >
                  {item.app ? <AppIcon initials={item.app.icon.initials} hue={item.app.icon.hue} size="sm" muted={item.app.state === 'stopped'} app={item.app} /> : null}
                  <span className="min-w-0 truncate font-[550]">{item.label}</span>
                  {item.hint ? <span className="min-w-0 flex-1 truncate text-xs text-[var(--ink-2)]">{item.hint}</span> : null}
                </div>
              </li>
            );
          })}
        </ul>
      </div>
    </div>,
    document.body,
  );
}
