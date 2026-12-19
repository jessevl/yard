/**
 * @file Dialog.tsx
 * @description Frameer's Modal, with a plain big title (titleStyle heading), and the keyboard behaviour it lacks: Escape closes, focus moves into the dialog when it opens (to the element marked `data-autofocus`, else the first control), Tab stays inside, and focus returns to what had it when the dialog closes. Wrapped here rather than copied; if Frameer's Modal gains these, this shrinks to a re-export.
 * The body scrolls on its own when the content is taller than the window (Frameer's Modal has no height limit on desktop), so the title and the footer stay in view; on a phone the Modal's full-screen layout already scrolls the content, and the cap here only keeps a very tall body inside it.
 * Used by: every Yard dialog.
 */
import { useEffect, useRef, type ReactNode } from 'react';
import { Modal } from '@frameer/components';

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

interface DialogProps {
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  size?: 'sm' | 'md' | 'lg' | 'xl' | '2xl' | '3xl' | '4xl';
}

export function Dialog({ title, onClose, children, footer, size = 'md' }: DialogProps) {
  const close = useRef(onClose);
  useEffect(() => {
    close.current = onClose;
  });

  useEffect(() => {
    const before = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const dialog = () => document.querySelector<HTMLElement>('[role="dialog"][aria-modal="true"]');
    // The modal mounts its portal one tick after opening.
    const focusTimer = setTimeout(() => {
      const root = dialog();
      if (!root || root.contains(document.activeElement)) return;
      (root.querySelector<HTMLElement>('[data-autofocus]') ?? root.querySelector<HTMLElement>(FOCUSABLE))?.focus();
    }, 30);
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.stopPropagation();
        close.current();
        return;
      }
      if (event.key !== 'Tab') return;
      const root = dialog();
      const items = root ? [...root.querySelectorAll<HTMLElement>(FOCUSABLE)] : [];
      const first = items[0];
      const last = items[items.length - 1];
      if (!first || !last) return;
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', onKey, true);
    return () => {
      clearTimeout(focusTimer);
      document.removeEventListener('keydown', onKey, true);
      before?.focus();
    };
  }, []);

  return (
    <Modal isOpen title={title} titleStyle="heading" onClose={onClose} size={size} footer={footer}>
      <div data-testid="dialog-body" className="-mx-2 max-h-[calc(100dvh-12rem)] overflow-y-auto overscroll-contain px-2 pb-1">
        {children}
      </div>
    </Modal>
  );
}
