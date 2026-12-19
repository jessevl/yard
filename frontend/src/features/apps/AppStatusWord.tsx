/**
 * @file AppStatusWord.tsx
 * @description An app's state as a dot and a word: green for running, orange for restarting or unhealthy, red for failed, quiet gray for stopped and for the states that are only in progress. The word is Yard's own (`appStatus`), so colour is never alone.
 * Used by: the Apps list (table, tiles and phone column) and the unmanaged row.
 */
import type { App } from '@/api';
import { appStatus } from '@/ui/status';
import { StatusDotWord } from '@/ui/StatusDotWord';

export function AppStatusWord({ app }: { app: Pick<App, 'state' | 'waitingFor'> }) {
  return <StatusDotWord status={appStatus(app.state, app.waitingFor)} />;
}
