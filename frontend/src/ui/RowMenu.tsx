/**
 * @file RowMenu.tsx
 * @description The "more" overflow button of a row, Drift's three-dot line icon at 22 px (24 px on a phone) in a 36 px button (44 px on a phone): opens a small menu of the row's actions and returns focus to the button when it closes. A real button with aria-haspopup, a `role="menu"` list of menu items, Arrow/Home/End to move, Escape or a click outside to close, and a red item for destructive actions (which should open a ConfirmDialog, not act at once). The menu is portalled and positioned from the button, so a table's scroll frame never clips it. Frameer's ContextMenu has no menu roles or keyboard movement, so this is Yard's own.
 * Used by: the rows of Apps, Docker, Shares, Routes and Backups.
 *
 * Example:
 *   <RowMenu label={`${name} actions`} items={[{ label: 'Restart', onSelect: restart }, { label: 'Remove…', danger: true, onSelect: askRemove }]} />
 */
import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { createPortal } from 'react-dom';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { LineIcon } from '@/icons/LineIcon';

export interface RowMenuItem {
  label: string;
  onSelect: () => void;
  /** Red text: removes or loses something. */
  danger?: boolean;
  disabled?: boolean;
}

interface Props {
  /** The button's accessible name, e.g. "Immich actions". */
  label: string;
  items: readonly RowMenuItem[];
}

const MENU_WIDTH = 200;

export function RowMenu({ label, items }: Props) {
  const mobile = useIsMobile();
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const open = at !== null;

  const close = (refocus: boolean) => {
    setAt(null);
    if (refocus) button.current?.focus();
  };

  const show = () => {
    const rect = button.current?.getBoundingClientRect();
    if (!rect) return;
    const height = items.length * 36 + 8;
    const left = Math.max(8, Math.min(rect.right - MENU_WIDTH, window.innerWidth - MENU_WIDTH - 8));
    const top = rect.bottom + 4 + height > window.innerHeight ? Math.max(8, rect.top - height - 4) : rect.bottom + 4;
    setAt({ left, top });
  };

  useEffect(() => {
    if (!open) return;
    menu.current?.querySelector<HTMLElement>('[role="menuitem"]:not([disabled])')?.focus();
    const onDown = (event: MouseEvent) => {
      if (event.target instanceof Node && !menu.current?.contains(event.target) && !button.current?.contains(event.target)) setAt(null);
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, [open]);

  const onKey = (event: KeyboardEvent) => {
    if (event.key === 'Escape') {
      event.stopPropagation();
      close(true);
      return;
    }
    if (event.key === 'Tab') {
      setAt(null);
      return;
    }
    const enabled = [...(menu.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? [])];
    const index = enabled.indexOf(document.activeElement as HTMLElement);
    const move = (to: number) => {
      event.preventDefault();
      enabled[(to + enabled.length) % enabled.length]?.focus();
    };
    if (event.key === 'ArrowDown') move(index + 1);
    else if (event.key === 'ArrowUp') move(index - 1);
    else if (event.key === 'Home') move(0);
    else if (event.key === 'End') move(enabled.length - 1);
  };

  return (
    <>
      <button
        ref={button}
        type="button"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => (open ? close(false) : show())}
        onKeyDown={(event) => {
          if (event.key === 'ArrowDown' && !open) {
            event.preventDefault();
            show();
          }
        }}
        className={`grid ${mobile ? 'h-11 w-11' : 'h-9 w-9'} flex-shrink-0 place-items-center rounded-[var(--radius-tree)] text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] aria-expanded:bg-[var(--active)]`}
      >
        <LineIcon name="more" size={mobile ? 24 : 22} inherit aria-hidden="true" />
      </button>
      {at
        ? createPortal(
            <div ref={menu} role="menu" aria-label={label} onKeyDown={onKey} className="fixed z-[999] flex flex-col rounded-2xl border border-[var(--line)] bg-[var(--paper)] p-1 shadow-[var(--shadow-float)]" style={{ left: at.left, top: at.top, width: MENU_WIDTH }}>
              {items.map((item) => (
                <button
                  key={item.label}
                  type="button"
                  role="menuitem"
                  disabled={item.disabled}
                  onClick={() => {
                    close(true);
                    item.onSelect();
                  }}
                  className={`h-9 rounded-[var(--radius-tree)] px-3 text-left text-[13px] hover:bg-[var(--hover)] focus-visible:bg-[var(--hover)] focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50 ${item.danger ? '' : 'text-[var(--ink)]'}`}
                  style={item.danger ? { color: 'var(--hue-red-ink)' } : undefined}
                >
                  {item.label}
                </button>
              ))}
            </div>,
            document.body,
          )
        : null}
    </>
  );
}
