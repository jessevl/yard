/**
 * @file moments.test.tsx
 * @description The small moments: the parcel bobs for six seconds then rests and its flaps open over half a second, reduced motion shows the final state; the slipped container and the keycaps draw in light and dark and keep still; the release-notes rules of the parcel.
 * Used by: the test run.
 */
import { render } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { YardStatus } from '@/api';
import * as containerModule from '../kit/container';
import { fakeContext, testFrame } from '../kit/test/fakeContext';
import { KEYS, drawKeys } from './drawKeys';
import { OPEN_MS, drawParcel } from './drawParcel';
import { drawSlipped } from './drawSlipped';
import { KeysPicture, ParcelPicture, SlippedPicture } from './index';
import { parcelDue, parcelLines } from './model';

const NOTES = ['## 0.2.0', '', '- Faster first load', '* Disks keep their lids', '- **Bold** and `code`', '- A fourth line', 'plain text'].join('\n');

function status(o: Partial<YardStatus> = {}): YardStatus {
  return {
    version: '0.2.0',
    image: 'ghcr.io/jessevl/yard:0.2.0',
    canUpdate: true,
    currentIsRelease: true,
    updateAvailable: false,
    tokenSet: false,
    updatingJob: '',
    check: { state: 'ok', latest: { version: '0.2.0', tag: 'v0.2.0', image: '', digest: '', notes: NOTES, url: '', publishedAt: '' } },
    lastOutcome: { status: 'succeeded', message: '', fromImage: '', toImage: '', fromVersion: '0.1.3', toVersion: '0.2.0', startedAt: '', finishedAt: '', steps: [], jobId: 'j' },
    ...o,
  };
}

describe('drawParcel', () => {
  it('bobs for six seconds after it arrives, then rests', () => {
    expect(drawParcel(fakeContext(), testFrame({ now: 1000 }), { opened: false, since: 0 })).toBe(true);
    expect(drawParcel(fakeContext(), testFrame({ now: 6001 }), { opened: false, since: 0 })).toBe(false);
  });
  it('opens its flaps over half a second and then rests', () => {
    expect(drawParcel(fakeContext(), testFrame({ now: OPEN_MS - 1 }), { opened: true, since: 0 })).toBe(true);
    expect(drawParcel(fakeContext(), testFrame({ now: OPEN_MS }), { opened: true, since: 0 })).toBe(false);
  });
  it('is still with reduced motion, light and dark, closed and open', () => {
    for (const dark of [false, true]) {
      for (const opened of [false, true]) {
        expect(drawParcel(fakeContext(), testFrame({ dark, reduced: true, w: 160, h: 120 }), { opened, since: 0 })).toBe(false);
      }
    }
  });
});

describe('drawSlipped', () => {
  it('draws one container beside its dashed bay and stays still', () => {
    const spy = vi.spyOn(containerModule, 'container');
    for (const dark of [false, true]) expect(drawSlipped(fakeContext(), testFrame({ dark, w: 168, h: 120 }))).toBe(false);
    expect(spy).toHaveBeenCalledTimes(2);
    spy.mockRestore();
  });
});

describe('drawKeys', () => {
  it('draws the three keycaps with their letters and stays still', () => {
    const ctx = fakeContext();
    expect(drawKeys(ctx, testFrame({ w: 180, h: 96 }))).toBe(false);
    expect(ctx.calls.fillText).toBe(3);
    expect(KEYS.map(([glyph]) => glyph)).toEqual(['g', 'a', '?']);
    expect(() => drawKeys(fakeContext(), testFrame({ dark: true, w: 180, h: 96 }))).not.toThrow();
  });
});

describe('pictures', () => {
  it('are sized decorations', () => {
    const { container } = render(
      <>
        <ParcelPicture opened={false} className="h-[120px] w-[160px]" />
        <SlippedPicture className="h-[120px] w-[168px]" />
        <KeysPicture className="h-[96px] w-[180px]" />
      </>,
    );
    expect([...container.children].every((c) => c.getAttribute('aria-hidden') === 'true')).toBe(true);
  });
});

describe('parcelDue', () => {
  it('is due after a successful update to the running version, until opened for it', () => {
    expect(parcelDue(status(), null)).toBe(true);
    expect(parcelDue(status(), '0.1.3')).toBe(true);
    expect(parcelDue(status(), '0.2.0')).toBe(false);
  });
  it('is not due without an outcome, after a failure or rollback, or when another version runs', () => {
    expect(parcelDue(null, null)).toBe(false);
    expect(parcelDue(status({ lastOutcome: null }), null)).toBe(false);
    for (const s of ['failed', 'rolled_back'] as const) {
      const outcome = { ...(status().lastOutcome as NonNullable<YardStatus['lastOutcome']>), status: s };
      expect(parcelDue(status({ lastOutcome: outcome }), null)).toBe(false);
    }
    expect(parcelDue(status({ version: '0.2.1' }), null)).toBe(false);
  });
});

describe('parcelLines', () => {
  it('takes the first three bullet lines of the running release', () => {
    expect(parcelLines(status())).toEqual(['Faster first load', 'Disks keep their lids', 'Bold and code']);
  });
  it('has none when the latest release is not the running one or has no bullets', () => {
    expect(parcelLines(status({ version: '0.1.9' }))).toEqual([]);
    expect(parcelLines(status({ check: { state: 'never' } }))).toEqual([]);
    expect(parcelLines(status({ check: { state: 'ok', latest: { ...(status().check.latest as NonNullable<YardStatus['check']['latest']>), notes: 'Just words.' } } }))).toEqual([]);
  });
});
