/**
 * @file updatesAlert.test.ts
 * @description Waiting security updates become one attention line, once, and never next to the real alert.
 */
import { describe, expect, it } from 'vitest';
import type { Alert, HostUpdates } from '@/api';
import { waitingUpdatesAlert } from './updatesAlert';

const updates = (security: number, unattended = true) => ({ counts: { total: security, security, regular: 0 }, unattended: { enabled: unattended } }) as unknown as HostUpdates;

describe('waitingUpdatesAlert', () => {
  it('says three security updates wait, and that the server installs them itself', () => {
    const [line] = waitingUpdatesAlert(updates(3), []);
    expect(line?.title).toBe('3 security updates are waiting for the server');
    expect(line?.detail).toBe('The server installs them by itself.');
    expect(line?.link).toBe('/host');
  });
  it('is quiet with none waiting or when the real alert is open', () => {
    expect(waitingUpdatesAlert(updates(0), [])).toEqual([]);
    expect(waitingUpdatesAlert(updates(3), [{ rule: 'host_updates' } as Alert])).toEqual([]);
    expect(waitingUpdatesAlert(null, [])).toEqual([]);
  });
});
