/**
 * @file shortcuts.test.tsx
 * @description The keyboard shortcuts: `?` opens the sheet, `g` then a letter within 1.5 s jumps to its section, nothing happens while typing in a field, an editable element or the terminal, or with a modifier held, and the sheet lists every shortcut in words.
 * Used by: the test run.
 */
import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ShortcutsDialog } from '@/shell/ShortcutsDialog';
import { GO_TARGETS, useAppShortcuts } from './shortcuts';

const GO_WINDOW_MS = 1500;

afterEach(() => {
  vi.restoreAllMocks();
});

function setup() {
  const go = vi.fn();
  const hook = renderHook(() => useAppShortcuts(go));
  return { go, hook };
}

describe('useAppShortcuts', () => {
  it('opens on ? and closes again', () => {
    const { hook } = setup();
    fireEvent.keyDown(window, { key: '?', shiftKey: true });
    expect(hook.result.current.open).toBe(true);
    act(() => hook.result.current.close());
    expect(hook.result.current.open).toBe(false);
  });

  it('goes where g then the letter says, for every target', () => {
    const { go } = setup();
    for (const target of GO_TARGETS) {
      fireEvent.keyDown(window, { key: 'g' });
      fireEvent.keyDown(window, { key: target.key });
      expect(go).toHaveBeenLastCalledWith(target.href);
    }
    expect(go).toHaveBeenCalledTimes(7);
    expect(GO_TARGETS.map((t) => t.href)).toEqual(['/', '/apps', '/storage', '/backups', '/network/addresses', '/people', '/alerts']);
  });

  it('forgets the g after 1.5 s, and a letter alone does nothing', () => {
    const { go } = setup();
    const now = vi.spyOn(Date, 'now');
    now.mockReturnValue(1000);
    fireEvent.keyDown(window, { key: 'g' });
    now.mockReturnValue(1000 + GO_WINDOW_MS + 1);
    fireEvent.keyDown(window, { key: 'a' });
    fireEvent.keyDown(window, { key: 'a' });
    expect(go).not.toHaveBeenCalled();
  });

  it('does nothing while typing in an input, a textarea, editable text or the terminal', () => {
    const { go, hook } = setup();
    const input = document.createElement('input');
    const area = document.createElement('textarea');
    const editable = document.createElement('div');
    editable.setAttribute('contenteditable', 'true');
    const term = document.createElement('div');
    term.className = 'xterm';
    const inner = document.createElement('div');
    term.appendChild(inner);
    document.body.append(input, area, editable, term);
    for (const el of [input, area, editable, inner]) {
      fireEvent.keyDown(el, { key: 'g' });
      fireEvent.keyDown(el, { key: 'a' });
      fireEvent.keyDown(el, { key: '?' });
    }
    expect(go).not.toHaveBeenCalled();
    expect(hook.result.current.open).toBe(false);
    for (const el of [input, area, editable, term]) el.remove();
  });

  it('ignores keys with Ctrl, Cmd or Alt held', () => {
    const { go } = setup();
    fireEvent.keyDown(window, { key: 'g', ctrlKey: true });
    fireEvent.keyDown(window, { key: 'a' });
    fireEvent.keyDown(window, { key: 'g', metaKey: true });
    fireEvent.keyDown(window, { key: 'a' });
    fireEvent.keyDown(window, { key: 'g' });
    fireEvent.keyDown(window, { key: 'a', altKey: true });
    expect(go).not.toHaveBeenCalled();
  });

  it('closes the sheet when a jump is made', () => {
    const { hook } = setup();
    fireEvent.keyDown(window, { key: '?' });
    fireEvent.keyDown(window, { key: 'g' });
    fireEvent.keyDown(window, { key: 'p' });
    expect(hook.result.current.open).toBe(false);
  });
});

describe('ShortcutsDialog', () => {
  it('lists every shortcut in words, under decorative keycaps', async () => {
    render(<ShortcutsDialog onClose={() => undefined} />);
    expect(await screen.findByText('This sheet')).toBeInTheDocument();
    expect(screen.getByText(/Show or hide the pane/)).toBeInTheDocument();
    for (const target of GO_TARGETS) expect(screen.getByText(`Go to ${target.label}`)).toBeInTheDocument();
    expect(document.querySelector('[aria-hidden="true"].h-\\[96px\\]')).not.toBeNull();
  });
});
