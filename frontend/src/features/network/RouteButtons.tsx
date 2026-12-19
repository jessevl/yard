/**
 * @file RouteButtons.tsx
 * @description The two buttons of a route row and the small icons they and the notes share: the lock (Yard sign-in in front: green and closed while on, grey and open while the route is open to the network; suite apps and Yard are always locked, so theirs is disabled and says so) and the globe (on the internet: orange while it is; Yard's own is dimmed and never works). Each is a real button with a name that says the state.
 * Used by: RouteRows.
 */
import type { SVGProps } from 'react';
import { Globe, Lock } from '@/icons/chrome';

/** The open padlock (the drawn set has only the closed one). */
export function Unlock(props: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" {...props}>
      <rect width="18" height="11" x="3" y="11" rx="2" />
      <path d="M7 11V7a5 5 0 0 1 9.9-1" />
    </svg>
  );
}

const BASE = 'grid h-9 w-9 flex-shrink-0 place-items-center rounded-[11px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-default';

const tone = (hue: string) => ({ background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` });

interface LockProps {
  /** The route's host, for the accessible name. */
  name: string;
  locked: boolean;
  /** Suite apps and Yard: locked for good. */
  fixed: boolean;
  busy?: boolean;
  onToggle: () => void;
}

export function LockButton({ name, locked, fixed, busy = false, onToggle }: LockProps) {
  const label = fixed
    ? `${name} always signs in with Yard`
    : locked
      ? `${name}: Yard sign-in in front. Press to open it to your network`
      : `${name}: open to anyone on your network. Press to put Yard sign-in in front`;
  const Icon = locked || fixed ? Lock : Unlock;
  return (
    <button type="button" aria-label={label} title={label} disabled={fixed || busy} onClick={onToggle} className={BASE} style={locked || fixed ? tone('green') : { background: 'var(--paper-3)', color: 'var(--ink-2)' }} data-testid="lock-button" aria-pressed={fixed ? true : locked}>
      <Icon className="h-[17px] w-[17px]" />
    </button>
  );
}

interface GlobeProps {
  name: string;
  on: boolean;
  /** Yard's own row: never on the internet. */
  never?: boolean;
  /** A route that cannot go out, like a .local one that is not a suite app's; the reason is the title. */
  busy?: boolean;
  onPress: () => void;
}

export function GlobeButton({ name, on, never = false, busy = false, onPress }: GlobeProps) {
  if (never) {
    return (
      <button type="button" disabled aria-label={`${name} is never on the internet`} title="Yard itself is never on the internet" className={BASE} style={{ background: 'var(--paper-3)', color: 'var(--ink-3)' }}>
        <Globe className="h-[17px] w-[17px]" />
      </button>
    );
  }
  const label = on ? `${name} is on the internet. Press to close it` : `Open ${name} to the internet`;
  return (
    <button type="button" aria-label={label} title={label} disabled={busy} onClick={onPress} className={BASE} style={on ? tone('orange') : { background: 'var(--paper-3)', color: 'var(--ink-2)' }} data-testid="globe-button" aria-pressed={on}>
      <Globe className="h-[17px] w-[17px]" />
    </button>
  );
}
