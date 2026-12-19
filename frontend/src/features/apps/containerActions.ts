/**
 * @file containerActions.ts
 * @description Running an action on one container of an app and the words about it: the notice while it runs and how the container last ended. Start, stop and restart finish before the request answers; recreate is a job, so the app is read again and its own topic brings the rest.
 * Used by: ContainerParts.
 */
import { requestErrorMessage, runContainerAction, type Container, type ContainerAction } from '@/api';
import { formatWhen } from '@/lib/format';
import { useAppsStore } from '@/stores/appsStore';

const DOING: Record<ContainerAction, string> = { start: 'Starting', stop: 'Stopping', restart: 'Restarting', recreate: 'Recreating' };

/** Runs a container action and reads the app again; resolves with the problem in words, or null. */
export async function runOnContainer(slug: string, container: Container, action: ContainerAction): Promise<string | null> {
  try {
    await runContainerAction(container.id, action);
    void useAppsStore.getState().loadApp(slug);
    return null;
  } catch (error) {
    return requestErrorMessage(error, `Yard could not ${action} ${container.service || container.name}.`);
  }
}

export function doingText(action: ContainerAction, container: Container): string {
  return `${DOING[action]} ${container.service || container.name}…`;
}

/** How the container last ended, in a line. */
export function endedText(c: Container): string {
  if (c.oomKilled) return 'Killed: it ran out of memory';
  if (c.state === 'running') return c.startedAt ? `Running since ${formatWhen(c.startedAt)}` : 'Running';
  if (c.finishedAt && c.exitCode) return `Exited with code ${c.exitCode} ${formatWhen(c.finishedAt)}`;
  if (c.finishedAt) return `Stopped ${formatWhen(c.finishedAt)}`;
  return c.status;
}
