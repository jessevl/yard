/**
 * @file jars.test.tsx
 * @description The disk jars: the model's steps (eighths with hysteresis, crack, offline, asleep) and words, the layer stacking, and the SVG (the level colour at 80 and 90 percent, layers by kind with other at the bottom, the crack and its light, the dashed and new jars, the dark lid, no lid for a bare filesystem, every width from 14 to 72).
 * Used by: the test run.
 */
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Disk } from '@/api';
import { DiskJar, FilesystemJar, NewJar } from './index';
import { layersFor, stackLayers } from './jarGeometry';
import { JarSvg } from './JarSvg';
import { filesystemJarModel, jarModel, jarWords } from './model';

function disk(patch: Partial<Disk> = {}): Disk {
  return {
    id: 'd1', serial: 'S1', name: 'data1', model: 'WD Red', path: '/dev/sdb', kind: 'HDD', size: 8e12, role: 'data', use: [], suggestedUse: [], useHint: '', mount: '/mnt/data1', fs: 'ext4', uuid: '', attached: true, mounted: true, new: false,
    hasData: true, ejected: false, managed: true, usage: { used: 4.9e12, size: 8e12 }, partitions: [], lastSeen: null, job: '', health: 'ok', findings: [], smartSupported: true, temperature: 34,
    powerOnHours: 100, wearUsed: -1, testRunning: false, asleep: false, tests: null, ...patch,
  };
}

describe('jarModel', () => {
  it('fills in eighths from the use, and is empty without a reading', () => {
    expect(jarModel(disk()).level).toBe(0.625); // 61.25% -> 5/8
    expect(jarModel(disk({ usage: { used: 8e12, size: 8e12 } })).level).toBe(1);
    expect(jarModel(disk({ usage: null })).level).toBe(0);
  });
  it('holds the level it showed until the use is well past the boundary (quarter-step hysteresis)', () => {
    const near = disk({ usage: { used: 0.69 * 8e12, size: 8e12 } }); // would round to 6/8 = 0.75, but 5/8 is held
    expect(jarModel(near, 0.625).level).toBe(0.625);
    expect(jarModel(near).level).toBe(0.75);
    expect(jarModel(disk({ usage: { used: 0.78 * 8e12, size: 8e12 } }), 0.625).level).toBe(0.75);
  });
  it('keeps the exact percent for the level colour', () => {
    expect(jarModel(disk()).percent).toBeCloseTo(61.25);
    expect(jarModel(disk({ usage: null })).percent).toBe(0);
    expect(filesystemJarModel({ used: 9, size: 10 }).percent).toBe(90);
  });
  it('cracks for a watched or failed disk only, red for failed', () => {
    expect(jarModel(disk({ health: 'ok' })).crack).toBe(false);
    expect(jarModel(disk({ health: 'unknown' })).crack).toBe(false);
    expect(jarModel(disk({ health: 'watch' }))).toMatchObject({ crack: true, failed: false });
    expect(jarModel(disk({ health: 'failed' }))).toMatchObject({ crack: true, failed: true });
  });
  it('is dashed when not attached and sleeps when the disk is in standby', () => {
    expect(jarModel(disk({ attached: false })).offline).toBe(true);
    expect(jarModel(disk()).sleeping).toBe(false);
    expect(jarModel(disk({ asleep: true })).sleeping).toBe(true);
  });
  it('a filesystem without a disk has no crack and no lid', () => {
    expect(filesystemJarModel({ used: 1, size: 2 })).toMatchObject({ level: 0.5, percent: 50, crack: false, sleeping: false, lid: false });
  });
});

describe('jarWords', () => {
  it('says the use, not attached, or asleep', () => {
    expect(jarWords(disk())).toBe('61% of 8 TB');
    expect(jarWords(disk({ attached: false }))).toBe('Not attached');
    expect(jarWords(disk({ asleep: true }))).toBe('61% of 8 TB · Asleep');
    expect(jarWords(disk({ asleep: true, usage: null }))).toBe('Asleep');
  });
});

describe('stacking', () => {
  it('is one files layer at the level without layers, and none when empty', () => {
    expect(layersFor(0.5)).toEqual([{ kind: 'files', percent: 50 }]);
    expect(layersFor(0)).toEqual([]);
  });
  it('scales the given layers to the stepped level', () => {
    const got = layersFor(0.5, [{ kind: 'files', percent: 30 }, { kind: 'appData', percent: 10 }]);
    expect(got.map((l) => Math.round(l.percent))).toEqual([38, 13]);
  });
  it('puts other at the bottom whatever the order, and every later layer on a seam', () => {
    const drawn = stackLayers([{ kind: 'files', percent: 30 }, { kind: 'other', percent: 10 }, { kind: 'appData', percent: 20 }]);
    expect(drawn.map((l) => l.kind)).toEqual(['other', 'files', 'appData']);
    expect(drawn[0]?.yb).toBe(88);
    expect(drawn[0]?.seam).toBeNull();
    expect(drawn[1]?.seam).not.toBeNull();
    expect(drawn[1]?.yb).toBe(drawn[0]?.yt);
  });
  it('keeps a thin layer visible', () => {
    const [l] = stackLayers([{ kind: 'files', percent: 0.1 }]);
    expect((l?.yb ?? 0) - (l?.yt ?? 0)).toBeGreaterThanOrEqual(3.2);
  });
});

describe('JarSvg', () => {
  const svgOf = (ui: React.ReactElement) => render(ui).container.querySelector('svg') as SVGSVGElement;
  it('is a decorative svg sized from its width', () => {
    const svg = svgOf(<DiskJar disk={disk()} size={72} />);
    expect(svg).toHaveAttribute('aria-hidden', 'true');
    expect(svg.getAttribute('width')).toBe('72');
    expect(svg.getAttribute('height')).toBe('94');
  });
  it.each([14, 24, 40, 72])('draws at %i px wide', (w) => {
    const svg = svgOf(<JarSvg width={w} model={jarModel(disk({ health: 'watch' }))} />);
    expect(svg.getAttribute('width')).toBe(String(w));
    expect(svg.querySelectorAll('path').length).toBeGreaterThan(3);
    expect(!!svg.querySelector('rect')).toBe(w >= 24); // the shine stripe is left out when too small to see
  });
  it('switches the level colour at 80 and 90 percent', () => {
    const level = (used: number) => svgOf(<DiskJar disk={disk({ usage: { used, size: 100 } })} size={40} />).getAttribute('data-level');
    expect([79, 80, 90, 91].map(level)).toEqual(['normal', 'watch', 'watch', 'critical']);
  });
  it('stacks layers by kind, other lowest, the lighter top on the top layer', () => {
    const svg = svgOf(<DiskJar disk={disk({ usage: { used: 80, size: 100 } })} size={72} layers={[{ kind: 'files', percent: 40 }, { kind: 'appData', percent: 20 }, { kind: 'other', percent: 20 }]} />);
    const kinds = [...svg.querySelectorAll('g')].map((g) => g.getAttribute('class'));
    expect(kinds).toEqual(['sp-k-other', 'sp-k-files', 'sp-k-appData']);
    expect(svg.querySelector('ellipse.sp-jar-top')).toHaveClass('sp-k-appData');
  });
  it('without layers fills one files layer', () => {
    const svg = svgOf(<DiskJar disk={disk()} size={40} />);
    expect([...svg.querySelectorAll('g')].map((g) => g.getAttribute('class'))).toEqual(['sp-k-files']);
  });
  it('has a clear glass when empty', () => {
    expect(svgOf(<DiskJar disk={disk({ usage: null })} size={40} />).querySelectorAll('g')).toHaveLength(0);
  });
  it('cracks with an orange light for a watch, red for a failure, none for a healthy disk', () => {
    const lights = (d: Disk) => [...svgOf(<DiskJar disk={d} size={72} />).querySelectorAll('circle')].map((c) => c.getAttribute('fill'));
    expect(lights(disk())).toEqual([]);
    expect(lights(disk({ health: 'watch' }))).toEqual(['var(--hue-orange-stroke)', 'var(--hue-orange-stroke)']);
    expect(lights(disk({ health: 'failed' }))[0]).toBe('var(--hue-red-stroke)');
  });
  it('is dashed with no liquid when not attached, and the new jar adds a plus', () => {
    const off = svgOf(<DiskJar disk={disk({ attached: false, health: 'failed' })} size={72} />);
    expect(off).toHaveAttribute('data-variant', 'offline');
    expect(off.querySelector('[stroke-dasharray]')).not.toBeNull();
    expect(off.querySelectorAll('g, circle')).toHaveLength(0);
    const fresh = svgOf(<NewJar size={72} />);
    expect(fresh).toHaveAttribute('data-variant', 'new');
    expect(fresh.querySelector('path[stroke-linecap="round"]')).not.toBeNull();
  });
  it('has a dark lid while asleep', () => {
    const lid = (d: Disk) => svgOf(<DiskJar disk={d} size={72} />).querySelector('ellipse[rx="31"]')?.getAttribute('fill');
    expect(lid(disk())).toBe('var(--jar-lid)');
    expect(lid(disk({ asleep: true }))).toBe('var(--jar-lid-sleep)');
  });
  it('a bare filesystem has no lid', () => {
    const svg = svgOf(<FilesystemJar used={1} total={2} />);
    expect(svg.querySelector('ellipse[rx="31"]')).toBeNull();
    expect(svg).toHaveAttribute('aria-hidden', 'true');
  });
});
