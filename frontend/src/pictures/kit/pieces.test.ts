/**
 * @file pieces.test.ts
 * @description Tests that every kit piece draws on a recording context in light and dark without throwing, and the few rules a piece carries (problems-only lamps, the container count of a bay, the lift, the dusk tint, the floodlight strength).
 * Used by: the test run.
 */
import { Clay } from '@frameer/clay/clay';
import { describe, expect, it, vi } from 'vitest';
import * as containerModule from './container';
import { dusk, lateOf } from '@frameer/clay/draw';
import { floodlight } from './lights';
import { server, tower, van } from './machines';
import type { BayModel, BayState } from './model';
import { bay, container, fence, ghost, gatePosts, ground, lamp, type Lamp } from './pieces';
import { circleXPath, circleYPath, cone, extrude, rect, roof, sub } from '@frameer/clay/shapes';
import { cloud, cottage, jar, mailbox } from './things';
import { fakeContext, testPalette } from './test/fakeContext';

function setup(dark: boolean) {
  const c = fakeContext();
  const yp = testPalette(dark);
  return { c, yp, K: new Clay(c, 200, 150, 40, yp) };
}

const model = (containers: number, state: BayState = 'running'): BayModel => ({ slug: 'a', name: 'A', colour: 'blue', containers, state, update: false });

describe.each([false, true])('pieces (dark: %s)', (dark) => {
  it('draws every piece without throwing', () => {
    const { K, yp, c } = setup(dark);
    const lamps: Lamp[] = ['ok', 'warn', 'bad', 'busy', 'off'];
    expect(() => {
      ground(K, 0, 0, 5.3, 3.25, yp, { bays: [[0.25, 1.75, 1.3, 1.16]] });
      fence(K, 5.3, 3.25, yp);
      fence(K, 5.3, 3.25, yp, { upTo: 0.5 });
      fence(K, 5.3, 3.25, yp, { upTo: 0 });
      gatePosts(K, 1.55, 2.75, 3.25, yp);
      ghost(K, 0, 0, 0, 1.1, yp);
      lamps.forEach((kind) => lamp(K, 0, 0, 1, kind, yp));
      container(K, 0, 0, 0, 1.1, yp.hue.blue.mid, yp, { off: true, decal: false });
      for (const state of ['running', 'warn', 'failed', 'busy', 'stopped'] as const) bay(K, 0, 0, model(4, state), yp, { mode: 'all' });
      server(K, 0, 0, 0, yp, { state: 'warn', mode: 'problems' });
      server(K, 0, 0, 0, yp, { power: false });
      tower(K, 4.85, 1, 2.3, 4.2, 1.6, yp);
      tower(K, 4.85, 1, 2.3, 4.2, null, yp);
      van(K, 1.75, 3.6, 0, yp, { hazard: 0.5 });
      van(K, 1.75, 3.6, 0, yp, { body: yp.g[2] });
      jar(K, 0, 0, 0, 0.62, 1.9, 0.6, yp.hue.blue.mid, yp, { crack: true, sleeping: true });
      jar(K, 0, 0, 0, 0.62, 1.9, 0.6, yp.hue.blue.mid, yp, { offline: true });
      cloud(K, 0, 0, 0, 1, yp);
      cloud(K, 0, 0, 0, 1, yp, yp.hue.red.soft);
      cottage(K, 0, 0, 1.2, 0.9, 0.7, yp.hue.orange.mid, true, yp);
      cottage(K, 0, 0, 1.2, 0.9, 0.7, yp.hue.orange.mid, false, yp);
      mailbox(K, 0, 0, yp, { flag: true, colour: yp.hue.green.mid, admin: true });
      mailbox(K, 0, 0, yp, { flag: false, colour: yp.hue.green.mid });
      mailbox(K, 0, 0, yp, { flag: false, colour: yp.hue.green.mid, ghost: true });
      cone(K, 0, 0, 0, 0.3, 0.8, yp.g[4]);
      circleYPath(K, 0, 0, 0, 0.2, Math.PI / 20);
      circleXPath(K, 0, 0, 0, 0.2, Math.PI / 20);
      extrude(K, rect(0, 0, 1, 1), 0, 0.3, yp.g[3]);
      roof(K, 0, 0, 1, 1, 1, 0.3, yp.g[4], yp.g[1]);
      sub(K, 1, 1, 0, 0.5);
      floodlight(K, 0, 0, yp, 1);
      dusk(c, 'night', dark);
      dusk(c, 'evening', dark);
    }).not.toThrow();
    expect(c.calls.fill).toBeGreaterThan(50);
  });

  it('fence draws fewer posts for a smaller share and none for zero', () => {
    const count = (upTo: number) => {
      const { K, yp, c } = setup(dark);
      fence(K, 5.3, 3.25, yp, { upTo });
      return c.calls.lineTo ?? 0;
    };
    expect(count(0)).toBe(0);
    expect(count(0.5)).toBeLessThan(count(1));
    expect(count(1)).toBeGreaterThan(0);
  });
});

describe('lamp', () => {
  it('draws nothing for ok in problems mode, but the other kinds and off still show', () => {
    const quiet = setup(false);
    lamp(quiet.K, 0, 0, 0, 'ok', quiet.yp, { mode: 'problems' });
    expect(quiet.c.calls).toEqual({});
    for (const kind of ['warn', 'bad', 'busy', 'off'] as const) {
      const s = setup(false);
      lamp(s.K, 0, 0, 0, kind, s.yp, { mode: 'problems' });
      expect(s.c.calls.arc, kind).toBe(1);
    }
  });

  it('draws ok in all mode, and a zero glow leaves the halo out', () => {
    const lit = setup(false);
    lamp(lit.K, 0, 0, 0, 'ok', lit.yp);
    expect(lit.c.calls.fillRect).toBe(1);
    const noGlow = setup(false);
    lamp(noGlow.K, 0, 0, 0, 'ok', noGlow.yp, { glow: 0 });
    expect(noGlow.c.calls.fillRect).toBeUndefined();
    expect(noGlow.c.calls.arc).toBe(1);
  });

  it('off is a bead without a halo', () => {
    const s = setup(false);
    lamp(s.K, 0, 0, 0, 'off', s.yp);
    expect(s.c.calls.fillRect).toBeUndefined();
  });
});

describe('bay', () => {
  it('calls container once per container, up to 4', () => {
    for (const [n, expected] of [[1, 1], [2, 2], [3, 3], [4, 4], [9, 4]] as const) {
      const spy = vi.spyOn(containerModule, 'container');
      const { K, yp } = setup(false);
      bay(K, 0, 0, model(n), yp, { mode: 'problems' });
      expect(spy).toHaveBeenCalledTimes(expected);
      spy.mockRestore();
    }
  });

  it('returns the top container spot, higher by the lift, and null for an empty bay', () => {
    const a = setup(false);
    const rest = bay(a.K, 0, 0, model(3), a.yp, { mode: 'problems' });
    const b = setup(false);
    const lifted = bay(b.K, 0, 0, model(3), b.yp, { mode: 'problems', liftTop: 0.4 });
    expect(rest).not.toBeNull();
    expect((lifted?.[2] ?? 0) - (rest?.[2] ?? 0)).toBeCloseTo(0.4, 6);
    expect(bay(a.K, 0, 0, model(0), a.yp, { mode: 'all' })).toBeNull();
  });

  it('puts a lamp on the top container only, and none when lampOn is false or the app is healthy in problems mode', () => {
    const withLamp = setup(false);
    bay(withLamp.K, 0, 0, model(4, 'failed'), withLamp.yp, { mode: 'problems' });
    const without = setup(false);
    bay(without.K, 0, 0, model(4, 'failed'), without.yp, { mode: 'problems', lampOn: false });
    const healthy = setup(false);
    bay(healthy.K, 0, 0, model(4, 'running'), healthy.yp, { mode: 'problems' });
    expect(withLamp.c.calls.fillRect).toBe(1);
    expect(without.c.calls.fillRect).toBeUndefined();
    expect(healthy.c.calls.fillRect).toBeUndefined();
  });

  it('shows a stopped app with a grey bead rather than a halo', () => {
    const s = setup(false);
    bay(s.K, 0, 0, model(2, 'stopped'), s.yp, { mode: 'problems' });
    expect(s.c.calls.fillRect).toBeUndefined();
  });
});

describe('lights', () => {
  it('lateOf is evening or night after 17:00 and before 05:00, else null', () => {
    expect([4, 5, 12, 16.9, 17, 20.9, 21, 23].map(lateOf)).toEqual(['night', null, null, null, 'evening', 'evening', 'night', 'night']);
  });

  it('dusk tints only by evening or night, over what is drawn', () => {
    const none = fakeContext();
    dusk(none, null, false);
    expect(none.calls).toEqual({});
    const night = fakeContext();
    dusk(night, 'night', false);
    expect(night.calls.fillRect).toBe(1);
    expect(night.globalCompositeOperation).toBe('source-atop');
  });

  it('floodlight draws a pole and bead off, and adds the glow when on', () => {
    const off = setup(false);
    floodlight(off.K, 0, 0, off.yp, 0);
    const on = setup(false);
    floodlight(on.K, 0, 0, on.yp, 1);
    expect(off.c.calls.fillRect).toBeUndefined();
    expect(on.c.calls.fillRect).toBe(2);
  });
});
