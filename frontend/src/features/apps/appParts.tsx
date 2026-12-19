/**
 * @file appParts.tsx
 * @description Small pieces the app screens share: the "open at" link (the app's route name, else its web port on this server's name) and the "New app" button with its ways in (compose file, single container; Git comes later).
 * Used by: AppsPage, AppDetailPage and the app side panel.
 */
import { useEffect, useId, useRef, useState } from 'react';
import type { App } from '@/api';
import { Box, ExternalLink, Folder, Globe } from '@/icons/chrome';
import { AppLink } from '@frameer/shell/AppLink';
import { CORAL_BUTTON } from '@/ui/controls';
import { useUpdatesStore } from '@/stores/updatesStore';
import { openTarget } from './updates/routeText';

export function OpenAt({ app }: { app: App }) {
  const routes = useUpdatesStore((s) => s.routes?.[app.slug]);
  const names = useUpdatesStore((s) => s.names);
  const target = openTarget(app, routes, names);
  if (!target) return <span className="text-[12.5px] text-[var(--ink-2)]">{app.hostNetwork ? 'host network' : '—'}</span>;
  const more = target.port === null ? Math.max(0, (routes?.length ?? 1) - 1) : 0;
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5">
      <a
        href={target.url}
        target="_blank"
        rel="noopener"
        aria-label={target.port === null ? `Open ${app.name} at ${target.label} (new tab)` : `Open ${app.name} on port ${target.port} (new tab)`}
        className="inline-flex min-w-0 items-center gap-1.5 rounded-sm text-[13px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
      >
        <span className="truncate">{target.label}</span>
        <ExternalLink className="h-3.5 w-3.5 flex-shrink-0" aria-hidden="true" />
      </a>
      {more > 0 ? <span className="flex-shrink-0 text-xs text-[var(--ink-2)]">+{more}</span> : null}
    </span>
  );
}

const WAYS = [
  { icon: Folder, title: 'From a compose file', line: 'Paste, upload or start from a blank file', href: '/apps/new?mode=compose' },
  { icon: Box, title: 'Single container', line: 'Image, ports, folders and settings in a form', href: '/apps/new?mode=container' },
  { icon: Globe, title: 'From a Git repository', line: 'Deploy a compose file and keep it in sync', href: null },
] as const;

/** The coral "New app" button opens the ways to add a single app (compose file, one container, later Git). The built-in suite is not here: it has its own "Pre-built apps" button beside it. */
export function NewAppMenu() {
  const [open, setOpen] = useState(false);
  const menuId = useId();
  const box = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  // Fixed to the viewport and clamped, so the menu never leaves the screen on a phone where the button sits at the left.
  const [at, setAt] = useState<{ left: number; top: number; width: number } | null>(null);
  useEffect(() => {
    if (!open) return;
    const place = () => {
      const rect = trigger.current?.getBoundingClientRect();
      if (!rect) return;
      const width = Math.min(300, window.innerWidth - 16);
      setAt({ left: Math.max(8, Math.min(rect.right - width, window.innerWidth - width - 8)), top: rect.bottom + 6, width });
    };
    place();
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [open]);
  useEffect(() => {
    if (!open) return;
    const close = (event: Event) => {
      if (event instanceof KeyboardEvent ? event.key === 'Escape' : !box.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener('keydown', close);
    document.addEventListener('pointerdown', close);
    return () => {
      document.removeEventListener('keydown', close);
      document.removeEventListener('pointerdown', close);
    };
  }, [open]);

  return (
    <div ref={box} className="relative">
      <button ref={trigger} type="button" className={CORAL_BUTTON} aria-expanded={open} aria-controls={open ? menuId : undefined} onClick={() => setOpen((v) => !v)}>
        <span aria-hidden="true" className="text-base leading-none">
          +
        </span>
        New app
      </button>
      {open && at ? (
        <div id={menuId} role="group" aria-label="Ways to add an app" style={{ left: at.left, top: at.top, width: at.width }} className="motion-pop fixed z-30 flex flex-col rounded-2xl border border-[var(--line)] bg-[var(--paper)] p-1.5 shadow-[var(--shadow-float)]">
          {WAYS.map(({ icon: Icon, title, line, href }) => {
            const inner = (
              <>
                <Icon className="mt-0.5 h-5 w-5 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                <span className="min-w-0 flex-1">
                  <span className="block text-[13.5px] font-[550] text-[var(--ink)]">{title}</span>
                  <span className="block text-[12.5px] text-[var(--ink-2)]">{line}</span>
                </span>
              </>
            );
            return href ? (
              <AppLink key={title} href={href} onClick={() => setOpen(false)} className="flex items-start gap-2.5 rounded-[var(--radius-tree)] p-2.5 text-left hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                {inner}
              </AppLink>
            ) : (
              <button key={title} type="button" disabled className="flex cursor-not-allowed items-start gap-2.5 rounded-[var(--radius-tree)] p-2.5 text-left">
                {inner}
                <span className="rounded-full bg-[var(--paper-3)] px-1.5 text-[11px] font-semibold text-[var(--ink-2)]">Later</span>
              </button>
            );
          })}
        </div>
      ) : null}
    </div>
  );
}
