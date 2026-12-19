/**
 * @file routeActions.ts
 * @description Closing a route to the internet, for the rows of Routes and the list on From the internet: the route is saved as it was with public off, so it keeps answering at home and on the tailnet. Resolves to the problem in words, or null when it worked (the shape ConfirmDialog takes).
 * Used by: RouteRows, PublicApps.
 */
import { requestErrorMessage, type Route } from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { toForm, toInput } from './routeForm';

export async function closePublic(route: Route): Promise<string | null> {
  try {
    await useNetworkStore.getState().save(route.id, toInput({ ...toForm(route), public: false, forwardAuth: true }));
    return null;
  } catch (reason) {
    return requestErrorMessage(reason, 'Yard could not close the route.');
  }
}
