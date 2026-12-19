/**
 * @file moveFixtures.ts
 * @description A move and a plan as the API sends them, for tests of every screen that shows one.
 * Used by: the tests of the moves store, the plan sheet, the remove dialog, the disk cards and the wizard step.
 */
import type { Move, MovePlan } from '@/api';

export function plan(patch: Partial<MovePlan> = {}): MovePlan {
  return {
    items: [{ source: '/mnt/data1/Lighthouse/books', dest: '/mnt/data2/apps/lighthouse/books', files: 4812, bytes: 12e9, conflicts: 0, totalBytes: 12e9 }],
    files: 4812,
    bytes: 12e9,
    conflicts: 0,
    totalBytes: 12e9,
    disks: [
      { serial: 'SYS', name: 'system', kind: 'NVMe', size: 5e11, freeBefore: 310e9, freeAfter: 310e9, freeAfterRemoval: 322e9, role: 'source', fits: true },
      { serial: 'D1', name: 'data1', kind: 'HDD', size: 8e12, freeBefore: 2.9e12, freeAfter: 2.888e12, freeAfterRemoval: 2.888e12, role: 'destination', fits: true },
    ],
    estimateSeconds: 120,
    appStops: ['Lighthouse'],
    confirmName: 'books',
    problems: [],
    ok: true,
    expires: '2026-11-09T12:30:00Z',
    ...patch,
  };
}

export function move(patch: Partial<Move> = {}): Move {
  return {
    id: 'k3j9x0a1b2c3d4e',
    kind: 'app-files',
    sources: ['/srv/yard/apps/lighthouse/books'],
    destination: '/mnt/data1/apps/lighthouse',
    sourceDisk: 'SYS',
    destDisk: 'D1',
    app: 'lighthouse',
    folder: '',
    options: { verifyChecksum: true, lowPriority: true },
    plan: plan(),
    state: 'planned',
    phase: '',
    progress: null,
    report: null,
    error: '',
    unit: '',
    actor: '',
    created: '2026-11-09T12:00:00Z',
    started: null,
    finished: null,
    pairs: [],
    ...patch,
  };
}
