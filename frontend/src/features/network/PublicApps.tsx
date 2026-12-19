/**
 * @file PublicApps.tsx
 * @description The apps that are open to the internet, one row each: the app's letters, its public name, the app and how it is guarded (Yard sign-in through the gate for a suite app, the app's own login for any other), "Opening" while its router step is not done, and a Close button that asks first. The list is the whole of what is open: a route still opening is marked, so it can be closed too.
 * Used by: InternetPage.
 */
import { useState } from 'react';
import type { Route } from '@/api';
import { Globe, Lock } from '@/icons/chrome';
import { useAppsStore } from '@/stores/appsStore';
import { AppIcon, OUTLINE_BUTTON } from '@/ui/controls';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { useNetworkStore } from '@/stores/networkStore';
import { NoteChip } from './RouteNotes';
import { closePublic } from './routeActions';
import { alwaysLocked } from './routeForm';
import { isOpen } from './publicModel';
import { routeHue, routeInitials, routeLabel } from './routeText';

export function PublicApps({ routes }: { routes: readonly Route[] }) {
  const apps = useAppsStore((s) => s.list?.apps);
  const [asking, setAsking] = useState<Route | null>(null);
  const gateOn = useNetworkStore((s) => s.gate?.enabled === true);
  return (
    <>
      <ul aria-label="Open to the internet" className="flex flex-col gap-2">
        {routes.map((route) => (
          <li key={route.id} className="flex items-center gap-3 rounded-2xl bg-[var(--paper-2)] p-3" data-testid={`public-${route.host}`}>
            <AppIcon initials={routeInitials(route)} hue={routeHue(route)} size="row" app={apps?.find((a) => a.slug === route.app)} />
            <div className="min-w-0 flex-1">
              <p className="break-all font-mono text-[13.5px] font-medium text-[var(--ink)]">{route.host}</p>
              <p className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[12.5px] text-[var(--ink-2)]">
                {routeLabel(route)}
                {alwaysLocked(route) || (route.forwardAuth && gateOn) ? (
                  <NoteChip hue="green" icon={<Lock />}>
                    Yard sign-in
                  </NoteChip>
                ) : route.forwardAuth ? (
                  <NoteChip hue="orange" icon={<Lock />}>
                    Closed: Sign in from the internet is off
                  </NoteChip>
                ) : (
                  <NoteChip hue="gray" icon={<Lock />}>
                    App’s own login
                  </NoteChip>
                )}
                {isOpen(route) ? null : <NoteChip hue="orange" icon={<Globe />}>Opening</NoteChip>}
              </p>
            </div>
            <button type="button" className={OUTLINE_BUTTON} aria-label={`Close ${route.host}`} onClick={() => setAsking(route)}>
              Close
            </button>
          </li>
        ))}
      </ul>
      {asking ? (
        <ConfirmDialog title={`Close ${asking.host}?`} actionLabel="Close it" onConfirm={() => closePublic(asking)} onClose={() => setAsking(null)}>
          <p className="text-[13.5px] text-[var(--ink)]">{asking.host} stops answering from the internet and Yard removes its name. At home and on your tailnet the app keeps working.</p>
        </ConfirmDialog>
      ) : null}
    </>
  );
}
