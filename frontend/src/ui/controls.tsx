/**
 * @file controls.tsx
 * @description The small controls, as Drift draws them: the app's initials tile in its hue, tab pills (Drift's `.tab`: paper-3 under the current one), the segmented pill group, the outline and coral pill buttons, and the banner.
 * Used by: every screen.
 */
import type { CSSProperties, ReactNode } from 'react';
import { SuiteIcon } from '@/icons/suite/SuiteIcon';
import { suiteIconId } from '@/icons/suite/suiteIconId';
import { LucideIcon } from '@frameer/components/ui';

/** The outline pill (`.obtn`); `sm` is 28 px. */
export const OUTLINE_BUTTON =
  'inline-flex h-8 flex-shrink-0 items-center justify-center gap-[7px] whitespace-nowrap rounded-full border border-[var(--line-2)] bg-[var(--paper)] px-[13px] text-[13px] font-medium text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-not-allowed disabled:opacity-60 disabled:hover:bg-[var(--paper)]';

/** The coral pill (`.cbtn`): white text on --coral-strong, 4.5:1 in both themes. */
export const CORAL_BUTTON =
  'inline-flex h-8 flex-shrink-0 items-center justify-center gap-[7px] whitespace-nowrap rounded-full bg-[var(--coral-strong)] px-3.5 text-[13px] font-medium text-white hover:brightness-105 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)] disabled:cursor-not-allowed disabled:opacity-60';

/** A 36 px toolbar button (`.tb`); always with an aria-label. */
export const TOOL_BUTTON =
  'flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-[var(--radius-tree)] text-[var(--ink-2)] hover:bg-[var(--hover)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] aria-pressed:bg-[var(--active)] aria-pressed:text-[var(--ink)]';

const ICON_SIZES = { sm: 'h-[18px] w-[18px] rounded-md text-[8.5px]', md: 'h-8 w-8 rounded-[10px] text-[12.5px]', row: 'h-9 w-9 rounded-[11px] text-[13.5px]', list: 'h-[38px] w-[38px] rounded-[12px] text-[13.5px]', lg: 'h-[52px] w-[52px] rounded-[15px] text-[19px]' } as const;
const ICON_PX = { sm: 18, md: 32, row: 36, list: 38, lg: 52 } as const;

/**
 * Letters stand in for an app's icon until the person picks a Lucide icon for it in Settings (`app.icon.glyph`, drawn in the tile's hue); the hue comes from the server and stays put. A suite app
 * (Harbour, Drift, Lighthouse, Reel) shows its real icon when `app` names it by slug or image. Overview, Backups, Updates, the apps list and the palette all draw through here.
 */
export function AppIcon({ initials, hue, size = 'row', muted = false, app }: { initials: string; hue: string; size?: keyof typeof ICON_SIZES; muted?: boolean; app?: { slug: string; image?: string; icon?: { glyph?: string } } }) {
  const suite = app ? suiteIconId(app) : null;
  const glyph = app?.icon?.glyph;
  if (suite) return <SuiteIcon id={suite} size={ICON_PX[size]} muted={muted} />;
  // A tinted tile, not flat letters: a soft fill-to-stroke wash and a hairline in the hue, with one capital (the server's "Im" reads as a word, "HA" stays as it is).
  const style = (
    muted
      ? { background: 'var(--paper-3)', color: 'var(--ink-2)' }
      : { background: `linear-gradient(150deg, var(--hue-${hue}-fill), color-mix(in srgb, var(--hue-${hue}-fill) 72%, var(--hue-${hue}-stroke)))`, color: `var(--hue-${hue}-ink)`, border: `1px solid color-mix(in srgb, var(--hue-${hue}-stroke) 38%, transparent)` }
  ) as CSSProperties;
  return (
    <span aria-hidden="true" className={`grid flex-shrink-0 place-items-center font-[650] tracking-[-0.02em] ${ICON_SIZES[size]}`} style={style}>
      {glyph ? <LucideIcon name={glyph} size={Math.round(ICON_PX[size] * 0.55)} /> : monogram(initials)}
    </span>
  );
}

/** One capital for "Im", "je" or "J"; two when the server sent two capitals ("HA"). */
function monogram(initials: string): string {
  const letters = initials.trim();
  return /^[A-Z]{2}/.test(letters) ? letters.slice(0, 2) : letters.slice(0, 1).toUpperCase();
}

export interface TabDef<T extends string> {
  id: T;
  label: string;
  count?: number;
  /** Disabled tabs still show, with the reason as their title. */
  disabled?: boolean;
}

interface TabsProps<T extends string> {
  tabs: readonly TabDef<T>[];
  current: T;
  onChange: (id: T) => void;
  label: string;
  /** The id prefix of the tab panels each tab controls. */
  idPrefix: string;
}

/** Tab pills with arrow-key movement, as WAI-ARIA tabs. */
export function Tabs<T extends string>({ tabs, current, onChange, label, idPrefix }: TabsProps<T>) {
  const move = (from: number, step: number) => {
    const enabled = tabs.filter((tab) => !tab.disabled);
    const index = enabled.findIndex((tab) => tab.id === tabs[from]?.id);
    const next = enabled[(index + step + enabled.length) % enabled.length];
    if (next) {
      onChange(next.id);
      document.getElementById(`${idPrefix}-tab-${next.id}`)?.focus();
    }
  };
  return (
    <div role="tablist" aria-label={label} className="flex flex-wrap gap-1 max-md:flex-nowrap max-md:overflow-x-auto max-md:[scrollbar-width:none]">
      {tabs.map((tab, index) => {
        const on = tab.id === current;
        return (
          <button
            key={tab.id}
            id={`${idPrefix}-tab-${tab.id}`}
            type="button"
            role="tab"
            aria-selected={on}
            aria-controls={`${idPrefix}-panel`}
            tabIndex={on ? 0 : -1}
            disabled={tab.disabled}
            onClick={() => onChange(tab.id)}
            onKeyDown={(event) => {
              if (event.key === 'ArrowRight') move(index, 1);
              if (event.key === 'ArrowLeft') move(index, -1);
            }}
            className={`inline-flex items-center gap-[5px] whitespace-nowrap rounded-[var(--radius-tree)] px-2.5 py-1.5 text-[13px] font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-not-allowed disabled:opacity-60 ${
              on ? 'bg-[var(--paper-3)] text-[var(--ink)]' : 'text-[var(--ink-2)] hover:text-[var(--ink)]'
            }`}
          >
            {tab.label}
            {tab.count !== undefined ? <span className="text-xs font-normal text-[var(--ink-2)]">{tab.count}</span> : null}
          </button>
        );
      })}
    </div>
  );
}

/** The segmented pill group (`.seg`): one choice of a few, as toggle buttons. */
export function Segmented<T extends string>({ options, value, onChange, label, fillOnPhone = false }: { options: readonly { value: T; label: string }[]; value: T; onChange: (value: T) => void; label: string; /** Stretches over the row on a phone so each choice is a full-size touch target. */ fillOnPhone?: boolean }) {
  return (
    <div role="group" aria-label={label} className={`inline-flex flex-shrink-0 gap-0.5 ${fillOnPhone ? 'max-md:w-full [&>button]:max-md:h-9 [&>button]:max-md:flex-1 [&>button]:max-md:justify-center [&>button]:max-md:whitespace-nowrap [&>button]:max-md:px-1 [&>button]:max-md:text-[12.5px]' : ''} rounded-full border border-[var(--line-2)] bg-[var(--paper)] p-0.5`}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
          className="inline-flex h-7 items-center rounded-full px-3 text-[13px] font-medium text-[var(--ink-2)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] aria-pressed:bg-[var(--paper-3)] aria-pressed:text-[var(--ink)]"
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}

interface BannerProps {
  tone?: 'neutral' | 'warn' | 'bad' | 'info';
  icon: ReactNode;
  title: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
  label?: string;
}

const BANNER_HUE = { warn: 'orange', bad: 'red', info: 'blue' } as const;

/** A strip with an icon tile, a title, a line and one action. Toned banners use the hue's fill and ink. */
export function Banner({ tone = 'neutral', icon, title, children, action, label }: BannerProps) {
  const style = (tone === 'neutral' ? {} : { background: `var(--hue-${BANNER_HUE[tone]}-fill)`, color: `var(--hue-${BANNER_HUE[tone]}-ink)`, borderColor: 'transparent' }) as CSSProperties;
  return (
    <section aria-label={label} className="flex flex-wrap items-center gap-3 rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-3.5 py-3 text-[13.5px] text-[var(--ink)]" style={style}>
      <span className="grid h-[30px] w-[30px] flex-shrink-0 place-items-center rounded-[10px] bg-[var(--paper)]">{icon}</span>
      <div className="flex min-w-0 flex-[1_1_320px] flex-col gap-0.5">
        <b className="font-semibold">{title}</b>
        {children ? <div className="text-[12.5px] text-[var(--ink)]">{children}</div> : null}
      </div>
      {action}
    </section>
  );
}

/** The red outline pill for removing things (`.obtn.danger`): the red hue's fill and ink, never coral. */
export const DANGER_BUTTON =
  'inline-flex h-8 flex-shrink-0 items-center justify-center gap-[7px] whitespace-nowrap rounded-full border border-[var(--hue-red-stroke)] bg-[var(--hue-red-fill)] px-3.5 text-[13px] font-medium text-[var(--hue-red-ink)] hover:brightness-95 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-not-allowed disabled:opacity-60';
