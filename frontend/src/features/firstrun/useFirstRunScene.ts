/**
 * @file useFirstRunScene.ts
 * @description What the first-run picture needs besides the step: how many disks the person can use (the jars; counted from the same list the Disks step shows, once the wizard has reached that step) and the first app's colour (the newest app the box runs, else Drift's, which the wizard suggests). The wizard store keeps no disk or app choice of its own, so the picture reads what exists.
 * Used by: SetupWizard.
 */
import { useEffect, useState } from 'react';
import { disksClient } from '@/api';
import { colourKeyOf, type ColourKey } from '@/pictures/kit/palette';
import { useAppsStore } from '@/stores/appsStore';

/** The disks that can hold data (the system disk does not), read once when `active`; 1 while unknown or when the server lists none. */
export function useUsableDisks(active: boolean): number {
  const [count, setCount] = useState(1);
  useEffect(() => {
    if (!active) return;
    let live = true;
    disksClient()
      .list()
      .then((list) => live && setCount(Math.max(1, (list ?? []).filter((d) => !d.system).length)))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [active]);
  return count;
}

/** The colour of the first app: the one the box runs, else Drift's. */
export function useFirstAppColour(): ColourKey {
  const first = useAppsStore((s) => s.list?.apps[0]);
  return first ? colourKeyOf(first) : 'drift';
}
