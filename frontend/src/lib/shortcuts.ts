/**
 * @file shortcuts.ts
 * @description Yard's keyboard shortcuts on Frameer's `createShortcuts`: `?` opens the shortcuts sheet, Ctrl or ⌘ + K opens the command palette (also from a field), `/` focuses the page's search field, and `g` followed within 1.5 s by a letter jumps to a section. Nothing fires while someone is typing (inputs, textareas, selects, editable text, the terminal) or when Ctrl, Alt or ⌘ is held, so no browser or app shortcut is shadowed. The keymap is also what the sheet shows (with ⌘\ for the pane, which the shell handles itself), so the two cannot drift apart.
 * Why the `.xterm` selector: the terminal's keys are the terminal's; Frameer's default list of fields does not know it.
 * Used by: shell/AppShell, shell/ShortcutsDialog.
 */
import { useCallback, useEffect, useState } from 'react';
import { createShortcuts, MOD_KEY, shortcutRows, type Shortcut, type ShortcutRow } from '@frameer/lib/shortcuts';

/** The jumps after `g`: the letter, where it goes, and what the sheet calls it. */
export const GO_TARGETS: ReadonlyArray<{ key: string; href: string; label: string }> = [
  { key: 'o', href: '/', label: 'Overview' },
  { key: 'a', href: '/apps', label: 'Apps' },
  { key: 's', href: '/storage', label: 'Storage' },
  { key: 'b', href: '/backups', label: 'Backups' },
  { key: 'n', href: '/network/addresses', label: 'Network' },
  { key: 'p', href: '/people', label: 'People' },
  { key: 'l', href: '/alerts', label: 'Alerts' },
];

const KEYMAP: readonly Shortcut<'app'>[] = [
  { id: 'help', scope: 'app', keys: ['?'], label: 'This sheet' },
  { id: 'palette', scope: 'app', keys: ['k'], mod: true, inFields: true, show: [MOD_KEY, 'K'], label: 'Jump to a page, an app or an action' },
  { id: 'search', scope: 'app', keys: ['/'], label: 'Search the list on this page' },
  ...GO_TARGETS.map((t): Shortcut<'app'> => ({ id: `go.${t.key}`, scope: 'app', keys: ['g', t.key], label: `Go to ${t.label}` })),
];

const shortcuts = createShortcuts(KEYMAP, { typing: 'input, textarea, select, [contenteditable=""], [contenteditable="true"], .xterm' });

/** The rows the sheet lists: the keymap, with the pane's chord (handled by the shell's own listener) after the first row. */
export function shortcutSheetRows(): ShortcutRow[] {
  const [help, ...rest] = shortcutRows(KEYMAP);
  return [...(help ? [help] : []), { keys: ['⌘\\'], label: 'Show or hide the pane (Ctrl+\\ on Windows and Linux)' }, ...rest];
}

/** "/": the first search field on the page that is on screen gets the focus. A page without one ignores the key. */
function focusSearch(): void {
  const field = [...document.querySelectorAll<HTMLInputElement>('input[type="search"]')].find((el) => el.offsetParent !== null);
  if (!field) return;
  field.focus();
  field.select();
}

/** Listens for the keys, and returns whether the sheet is open. `go` is the router's push. */
export function useAppShortcuts(go: (href: string) => void): { open: boolean; close: () => void; palette: boolean; setPalette: (open: boolean) => void; openSheet: () => void } {
  const [open, setOpen] = useState(false);
  const [palette, setPalette] = useState(false);
  useEffect(() => {
    const off = [
      shortcuts.register('help', () => setOpen(true)),
      shortcuts.register('palette', () => setPalette((now) => !now)),
      shortcuts.register('search', () => focusSearch()),
    ];
    for (const t of GO_TARGETS) {
      off.push(
        shortcuts.register(`go.${t.key}`, () => {
          setOpen(false);
          go(t.href);
        }),
      );
    }
    return () => off.forEach((remove) => remove());
  }, [go]);
  shortcuts.useListener();
  return { open, close: useCallback(() => setOpen(false), []), palette, setPalette, openSheet: useCallback(() => setOpen(true), []) };
}
