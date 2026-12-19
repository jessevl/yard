/**
 * @file Page.tsx
 * @description The stage's page frame: 24/28 px padding with 20 px between blocks (14 px on a phone), and the page header, a 26 px title over a quiet line with the page's actions at the end. Also the error line every screen shows when a read fails.
 * Used by: every screen.
 */
import type { ReactNode } from 'react';
import { AlertTriangle } from '@/icons/chrome';
import { useIsMobile } from '@frameer/shell/useShellMode';

export function Page({ children, label, testId }: { children: ReactNode; label?: string; testId?: string }) {
  const mobile = useIsMobile();
  return (
    <div aria-label={label} data-testid={testId} className={`flex min-w-0 flex-col ${mobile ? 'gap-3 px-3.5 pb-4 pt-1.5' : 'gap-5 px-7 pb-9 pt-6'}`}>
      {children}
    </div>
  );
}

interface PageHeaderProps {
  title: string;
  sub?: ReactNode;
  icon?: ReactNode;
  actions?: ReactNode;
}

/** On a phone the shell's large title already names the page, so the header keeps only its quiet line and actions. */
export function PageHeader({ title, sub, icon, actions }: PageHeaderProps) {
  const mobile = useIsMobile();
  return (
    <div className="flex flex-wrap items-end gap-2.5">
      {icon}
      <div className={`min-w-0 ${icon && mobile ? 'flex-[1_1_0%]' : 'flex-[1_1_320px]'}`}>
        <h1 className={mobile ? 'sr-only' : 'text-[26px] font-bold leading-8 tracking-[-0.025em] text-[var(--ink)]'}>{title}</h1>
        {sub ? <div className={`text-[12.5px] text-[var(--ink-2)] ${mobile ? '' : 'mt-1'}`}>{sub}</div> : null}
      </div>
      {actions && icon && mobile ? <div className="flex basis-full flex-wrap items-center gap-2">{actions}</div> : actions}
    </div>
  );
}

export function ErrorLine({ message }: { message: string | null | undefined }) {
  if (!message) return null;
  return (
    <p role="alert" className="flex items-start gap-2 rounded-[var(--radius-tree)] border border-[var(--line)] px-3 py-2 text-[13px]" style={{ background: 'var(--hue-red-fill)', color: 'var(--hue-red-ink)' }}>
      <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
      {message}
    </p>
  );
}

/**
 * What a page shows while its first read is on the way: quiet blocks the size of what will replace them, so nothing below moves when the data arrives (no layout shift). Give the heights of the blocks (px) in page order; blocks sharing a row go in one inner array.
 */
export function PageSkeleton({ rows, label = 'Reading…' }: { rows: ReadonlyArray<number | readonly number[]>; label?: string }) {
  const mobile = useIsMobile();
  return (
    <div role="status" aria-busy="true" aria-label={label} className={`flex flex-col ${mobile ? 'gap-3' : 'gap-5'}`}>
      {rows.map((row, index) => {
        const heights = typeof row === 'number' ? [row] : row;
        return (
          <div key={index} className={`grid gap-3 ${heights.length > 1 && !mobile ? 'grid-cols-2' : 'grid-cols-1'}`}>
            {heights.map((height, at) => (
              <div key={at} style={{ height }} className="animate-pulse rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--hover)]" />
            ))}
          </div>
        );
      })}
    </div>
  );
}
