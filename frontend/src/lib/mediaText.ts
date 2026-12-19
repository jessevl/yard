/**
 * @file mediaText.ts
 * @description The words and rules of the media stack screens: app names, the password rule and how a setup job reads as a status (always an icon and a word). Pure, so the page, the sheet and the panel agree.
 * Used by: the Media group, the media setup sheet and the media panel.
 */
import type { Job } from '@/api';
import { isMediaId, MEDIA_NAMES } from '@/icons/mediaMarks';
import type { Status } from '@/ui/status';

export const mediaName = (id: string): string => (isMediaId(id) ? MEDIA_NAMES[id] : id);

export const PASSWORD_MIN = 10;

export const passwordHelp = `At least ${PASSWORD_MIN} characters. Change it later in each app's panel.`;

/** A setup job's state as a status: waiting, what it says it is doing, Ready or Failed. */
export function setupStatus(job: Pick<Job, 'status' | 'message'> | undefined, idle = 'Starting'): Status {
  switch (job?.status) {
    case undefined:
    case 'queued':
      return { tone: 'neutral', icon: 'dot', label: 'Waiting' };
    case 'running':
      return { tone: 'info', icon: 'spin', label: job.message || idle };
    case 'succeeded':
      return { tone: 'ok', icon: 'check', label: 'Ready' };
    case 'failed':
      return { tone: 'bad', icon: 'x', label: 'Failed' };
    case 'cancelled':
      return { tone: 'neutral', icon: 'stop', label: 'Cancelled' };
  }
}
