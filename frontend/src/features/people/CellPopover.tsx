/**
 * @file CellPopover.tsx
 * @description A small floating panel that opens under a matrix cell (Frameer's Popover in a portal, so the table's scroll never clips it). Escape and a click outside close it and give the focus back to the cell; the first control takes focus when it opens.
 * Used by: AccessMatrix.
 */
import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Popover } from '@frameer/components';

export function CellPopover({ anchor, label, onClose, children }: { anchor: RefObject<HTMLElement | null>; label: string; onClose: () => void; children: ReactNode }) {
  const panel = useRef<HTMLDivElement>(null);
  // The cell is mounted when its popover opens, so its place is known at the first render.
  const [place] = useState<{ left: number; top: number } | null>(() => {
    const rect = anchor.current?.getBoundingClientRect();
    if (!rect) return null;
    const width = Math.min(300, window.innerWidth - 16);
    return { left: Math.max(8, Math.min(rect.left, window.innerWidth - width - 8)), top: rect.bottom + 6 };
  });
  // The parent builds a new onClose on every render; the listeners must not be rebuilt (and the focus moved) each time.
  const close = useRef(onClose);
  useEffect(() => {
    close.current = onClose;
  });

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      close.current();
      anchor.current?.focus();
    };
    const onDown = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!panel.current?.contains(target) && !anchor.current?.contains(target)) close.current();
    };
    document.addEventListener('keydown', onKey);
    document.addEventListener('pointerdown', onDown);
    panel.current?.querySelector<HTMLElement>('[aria-checked="true"], [aria-pressed="true"], button')?.focus();
    return () => {
      document.removeEventListener('keydown', onKey);
      document.removeEventListener('pointerdown', onDown);
    };
  }, [anchor, place]);

  if (!place) return null;
  return createPortal(
    <Popover ref={panel} width="xl" padding="sm" style={{ position: 'fixed', left: place.left, top: place.top, zIndex: 60 }} className="motion-pop shadow-[var(--shadow-float)]">
      <div role="dialog" aria-label={label} className="flex flex-col gap-1">
        {children}
      </div>
    </Popover>,
    document.body,
  );
}
