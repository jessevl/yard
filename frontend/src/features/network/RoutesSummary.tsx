/**
 * @file RoutesSummary.tsx
 * @description The head of Routes: the clay rings of reach (Yard in the middle on home and away, a puck per route in its app's colour, public ones on the internet ring) in one card with their legend: Home and away, Internet and Yard sign-in, each with a count and one line. The picture is decoration; the legend carries the meaning.
 * Used by: RoutesTab.
 */
import { useMemo } from 'react';
import type { Route } from '@/api';
import { Lock } from '@/icons/chrome';
import { RingsPicture } from '@/pictures/network';
import { ringsModel } from '@/pictures/network/model';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { useAppsStore } from '@/stores/appsStore';
import { summarise } from './routesSummary';

function Line({ mark, children, note }: { mark: React.ReactNode; children: React.ReactNode; note: string }) {
  return (
    <li className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5 text-[14px] text-[var(--ink)]">
      <span aria-hidden="true" className="flex h-3.5 w-3.5 flex-shrink-0 items-center justify-center self-center">
        {mark}
      </span>
      <span className="min-w-0 flex-1 max-sm:basis-[calc(100%-2rem)]">{children}</span>
      <span className="ml-auto text-[12.5px] text-[var(--ink-2)] max-sm:ml-6 max-sm:basis-full">{note}</span>
    </li>
  );
}

const dot = (hue: string) => <span className="h-2.5 w-2.5 rounded-full" style={{ background: `var(--hue-${hue}-ink)` }} />;

export function RoutesSummary({ routes, hasYard }: { routes: readonly Route[]; hasYard: boolean }) {
  const apps = useAppsStore((s) => s.list?.apps);
  const mobile = useIsMobile();
  const model = useMemo(() => ringsModel(routes, apps ?? []), [routes, apps]);
  const lines = summarise(routes, hasYard);
  const routeWord = (n: number) => `${n} ${n === 1 ? 'route' : 'routes'}`;
  return (
    <section aria-label="Reach" className="flex items-center gap-5 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4 max-sm:flex-col max-sm:items-stretch max-sm:gap-3" data-testid="routes-summary">
      <RingsPicture model={model} className={`${mobile ? 'h-[56px]' : 'h-[200px] w-[260px]'} flex-shrink-0 overflow-hidden rounded-[var(--radius-card)]`} />
      <ul className="flex min-w-0 flex-1 flex-col gap-3">
        <Line mark={dot('green')} note={lines.home.note}>
          <b className="font-[600]">Home and away</b> · {routeWord(lines.home.count)}
        </Line>
        <Line mark={dot('orange')} note={lines.internet.note}>
          <b className="font-[600]">Internet</b> · {routeWord(lines.internet.count)}
        </Line>
        <Line mark={<Lock className="h-3.5 w-3.5 text-[var(--hue-green-ink)]" />} note={lines.signIn.note}>
          <b className="font-[600]">Yard sign-in</b> · {lines.signIn.locked} of {lines.signIn.total}
        </Line>
      </ul>
    </section>
  );
}
