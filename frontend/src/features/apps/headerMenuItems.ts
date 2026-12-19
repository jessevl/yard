/**
 * @file headerMenuItems.ts
 * @description The items of an app header's "…" menu, by what is true of the app now: Review update, Roll back (History holds a version to go back to), Recreate, Shell, Logs, Adopt (an app Yard did not start) and a red Remove. Pure, so the choice is tested.
 * Used by: AppHeaderActions.
 */
import type { App, AppAction } from '@/api';
import type { RowMenuItem } from '@/ui/RowMenu';

export interface HeaderMenuActions {
  onShell: () => void;
  onRemove: () => void;
  onAdopt: () => void;
  onReview: () => void;
  onRollback: () => void;
  onLogs: () => void;
}

/** The "…" items for an app header, by what is true of the app now. Pure so the choice is tested. */
export function headerMenuItems(app: App, can: { rollback: boolean; review: boolean; busy: boolean }, run: (action: AppAction) => void, on: HeaderMenuActions): RowMenuItem[] {
  const shellable = app.containers.some((c) => c.state === 'running');
  const items: RowMenuItem[] = [];
  if (can.review) items.push({ label: 'Review update', onSelect: on.onReview });
  if (can.rollback) items.push({ label: 'Roll back…', onSelect: on.onRollback });
  if (app.managed) items.push({ label: 'Recreate', disabled: can.busy, onSelect: () => run('recreate') });
  items.push({ label: 'Shell', disabled: !shellable, onSelect: on.onShell }, { label: 'Logs', onSelect: on.onLogs });
  if (!app.managed && app.adoptable) items.push({ label: 'Adopt…', onSelect: on.onAdopt });
  if (app.managed) items.push({ label: 'Remove…', danger: true, onSelect: on.onRemove });
  return items;
}
