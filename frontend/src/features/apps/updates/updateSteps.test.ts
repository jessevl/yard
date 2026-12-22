/**
 * @file updateSteps.test.ts
 * @description The update's four steps follow the job: backing up, downloading, restarting with the health wait, done, going back, gone back and a failure before the restart.
 */
import { describe, expect, it } from 'vitest';
import { updateProgress } from './updateSteps';

const job = (status: string, progress: number, message = '') => ({ kind: 'app.update', status, progress, message }) as Parameters<typeof updateProgress>[0];

describe('updateProgress', () => {
  it('starts at the backup', () => {
    const p = updateProgress(job('running', 3, 'Backing up before the update'));
    expect(p.steps).toEqual({ backup: 'current', download: 'todo', swap: 'todo', health: 'todo' });
    expect(p.ending).toBe('running');
  });

  it('downloads after it, with the backup done', () => {
    expect(updateProgress(job('running', 8, 'Downloading new images')).steps).toEqual({ backup: 'done', download: 'current', swap: 'todo', health: 'todo' });
  });

  it('waits for health once it restarted, with the swap done', () => {
    const p = updateProgress(job('running', 50, 'Restarting with the new images'));
    expect(p.steps).toEqual({ backup: 'done', download: 'done', swap: 'done', health: 'current' });
    expect(p.ending).toBe('running');
  });

  it('is all done when the job succeeded', () => {
    const p = updateProgress(job('succeeded', 100, 'Updated'));
    expect(Object.values(p.steps)).toEqual(['done', 'done', 'done', 'done']);
    expect(p.ending).toBe('updated');
  });

  it('says it is going back, then that it went back', () => {
    const going = updateProgress(job('running', 75, 'Going back to the previous images'));
    expect(going).toMatchObject({ ending: 'went-back', goingBack: true });
    const back = updateProgress(job('failed', 75, 'Going back to the previous images'), 'rolled_back');
    expect(back).toMatchObject({ ending: 'went-back', goingBack: false });
    expect(back.steps.swap).toBe('done');
  });

  it('stops at the health step if going back failed or was interrupted', () => {
    const failed = updateProgress(job('failed', 75, 'Going back to the previous images'), 'rollback_failed');
    expect(failed).toMatchObject({ ending: 'failed', goingBack: false, steps: { health: 'current' } });
    expect(updateProgress(job('cancelled', 50)).ending).toBe('failed');
  });

  it('stops at the step a failure before the restart happened in', () => {
    const p = updateProgress(job('failed', 3, 'Backing up before the update'));
    expect(p.ending).toBe('failed');
    expect(p.steps.backup).toBe('current');
    expect(updateProgress(job('failed', 8, 'Downloading new images')).steps.download).toBe('current');
  });

  it('shows the first step before the job record arrives', () => {
    expect(updateProgress(undefined).steps.backup).toBe('current');
  });
});
