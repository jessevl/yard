/**
 * @file RouteNotes.tsx
 * @description What sits under a route's row as chips in the status hues, each with an icon and words: "On the internet" with how it is guarded (Yard sign-in for a suite app, the app's own login otherwise), "Anyone on your network" with the open-port line when the app also answers directly, "Plain HTTP at home", and the route's problem as a sentence with what it means and the buttons that mend it (routeProblems).
 * Used by: RouteRows.
 */
import type { ReactNode } from 'react';
import type { Route } from '@/api';
import { AlertTriangle, Globe, Lock } from '@/icons/chrome';
import { AppLink } from '@frameer/shell/AppLink';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Unlock } from './RouteButtons';
import { routeProblemHelp } from './routeProblems';
import { alwaysLocked } from './routeForm';
import { useNetworkStore } from '@/stores/networkStore';

export function NoteChip({ hue, icon, children }: { hue: 'orange' | 'green' | 'gray'; icon: ReactNode; children: ReactNode }) {
  return (
    <span className="inline-flex min-h-[26px] items-center gap-1.5 rounded-[14px] px-2.5 py-[3px] text-[12.5px] font-[600]" style={{ background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` }}>
      <span aria-hidden="true" className="flex h-3.5 w-3.5 items-center justify-center [&>svg]:h-3.5 [&>svg]:w-3.5">
        {icon}
      </span>
      {children}
    </span>
  );
}

interface Props {
  route: Route;
  /** On the internet: the route itself, or its public twin (routeTwins). */
  online: boolean;
  /** The port an app of this route publishes to the whole network, when it does (Connection lists it). */
  openPort?: number;
  /** A failed save, shown as it came. */
  error?: string;
  onEdit: () => void;
  /** Yard sign-in guards the public name (the route's own, or its public twin's). */
  yardSignIn?: boolean;
}

export function RouteNotes({ route, online, openPort, error, onEdit, yardSignIn = false }: Props) {
  const suite = alwaysLocked(route);
  const gateOn = useNetworkStore((s) => s.gate?.enabled === true);
  const open = !route.public && !route.forwardAuth && !suite;
  const help = !error && route.problem ? routeProblemHelp(route.problem, route) : null;
  const sentence = error || route.problem;
  if (!online && !open && !route.homeHttp && !sentence) return null;
  return (
    <div className="col-span-full -mt-1 flex flex-col gap-2 pb-1 pl-[46px] max-sm:pl-0">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
        {online ? (
          <>
            <NoteChip hue="orange" icon={<Globe />}>
              On the internet
            </NoteChip>
            {suite || (yardSignIn && gateOn) ? (
              <NoteChip hue="green" icon={<Lock />}>
                Yard sign-in
              </NoteChip>
            ) : yardSignIn ? (
              <NoteChip hue="orange" icon={<AlertTriangle />}>
                Closed: Sign in from the internet is off
              </NoteChip>
            ) : (
              <NoteChip hue="gray" icon={<Lock />}>
                App’s own login
              </NoteChip>
            )}
          </>
        ) : null}
        {open ? (
          <>
            <NoteChip hue="orange" icon={<Unlock />}>
              Anyone on your network
            </NoteChip>
            {openPort ? (
              <span className="text-[12.5px] text-[var(--ink-2)]">
                Also open directly on port {openPort}, without HTTPS.{' '}
                <AppLink href="/network/connection" className="text-[var(--coral-ink)] underline">
                  Connection
                </AppLink>
              </span>
            ) : null}
          </>
        ) : null}
        {route.homeHttp ? <NoteChip hue="gray" icon={<Unlock />}>Plain HTTP at home</NoteChip> : null}
      </div>
      {sentence ? (
        <div className="flex flex-col gap-1.5 text-[12.5px]" data-testid={`route-help-${route.host}`}>
          <div className="flex flex-wrap items-center gap-2">
            <NoteChip hue="orange" icon={<AlertTriangle />}>
              <span role="status">{sentence}</span>
            </NoteChip>
          </div>
          {help ? (
            <>
              <span className="text-[var(--ink-2)]">{help.text}</span>
              <span className="flex flex-wrap gap-2">
                {help.actions.includes('app') ? (
                  <AppLink href={`/apps/${route.app}`} className={OUTLINE_BUTTON}>
                    Open the app
                  </AppLink>
                ) : null}
                {help.actions.includes('edit') ? (
                  <button type="button" className={OUTLINE_BUTTON} onClick={onEdit}>
                    Edit the route
                  </button>
                ) : null}
              </span>
            </>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
