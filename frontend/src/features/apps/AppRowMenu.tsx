/**
 * @file AppRowMenu.tsx
 * @description The "…" menu of an app row: Open, Start (stopped) or Restart and Stop, Recreate (apps Yard manages), Shell, Logs and Remove. Each action is the same job the app's panel starts, so its progress shows on the app's page; Shell and Remove ask the page to open their dialog, because the dialogs live there. Remove is red and opens the typed confirmation.
 * Used by: AppsPage (table, tiles and the phone column).
 */
import { useRouter } from '@tanstack/react-router';
import type { App } from '@/api';
import { RowMenu } from '@/ui/RowMenu';
import { appMenuItems } from './appMenuItems';

export function AppRowMenu({ app, onShell, onRemove }: { app: App; onShell: () => void; onRemove: () => void }) {
  const router = useRouter();
  return <RowMenu label={`${app.name} actions`} items={appMenuItems(app, (href) => router.history.push(href), onShell, onRemove)} />;
}
