/**
 * @file DeleteRouteDialog.tsx
 * @description Deleting a route: the person types the route's name; the dialog says the name stops working but the app keeps running and its data stays.
 * Used by: RouteEditor and the routes table's row menu.
 */
import type { Route } from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';

export function DeleteRouteDialog({ route, onClose, onDeleted }: { route: Route; onClose: () => void; onDeleted?: () => void }) {
  return (
    <ConfirmDialog
      title={`Delete ${route.host}?`}
      word={route.host}
      actionLabel="Delete route"
      onConfirm={async () => {
        const problem = await useNetworkStore.getState().remove(route.id);
        if (!problem) onDeleted?.();
        return problem;
      }}
      onClose={onClose}
    >
      <p className="text-[13.5px] text-[var(--ink)]">
        {route.host} stops answering, on every way in it has now. {route.app ? `The app ${route.app} keeps running and nothing in it is deleted.` : 'Whatever it pointed at keeps running and nothing in it is deleted.'} You can add the route again.
      </p>
    </ConfirmDialog>
  );
}
