/**
 * @file layers.test.ts
 * @description Tests of the layer stubs: they draw nothing and report nothing moving until later packages fill them (the floodlights are tested in floodlights.test.ts).
 * Used by: the test run.
 */
import { Clay } from '@frameer/clay/clay';
import { describe, expect, it } from 'vitest';
import { fakeContext, testFrame, testPalette } from '../../kit/test/fakeContext';
import { yardModel } from '../model';
import { drawBackupVan } from './backupVan';
import { craneHook } from './beat';
import { drawPower, lampLit } from './power';
import { drawTrees } from './trees';
import type { LayerArgs } from './types';
import { drawWeather } from './weather';

function args(hour: number, dark = false): LayerArgs {
  const c = fakeContext();
  const yp = testPalette(dark);
  const model = yardModel({ apps: [], alerts: [], summary: null, backups: null, offline: false, hovered: null });
  return { K: new Clay(c, 100, 100, 30, yp), c, yp, model, frame: testFrame({ dark }), hour, seen: () => 0 };
}

describe('layer stubs', () => {
  it('draw nothing and move nothing', () => {
    const a = args(12);
    expect(drawTrees(a)).toBeUndefined();
    expect(drawWeather(a)).toBe(false);
    expect(drawBackupVan(a)).toBe(false);
    expect(drawPower(a)).toBe(false);
    expect(craneHook(a)).toBeNull();
    expect(lampLit(a, 'immich')).toBe(true);
    expect(lampLit(a, 'office')).toBe(true);
  });
});
