/**
 * @file people.test.tsx
 * @description The mailboxes: the flag is up only when the home folder changed today in local time, the colour is the person's own, the admin has the knob, the words under a box, and the drawing (light, dark, still, with and without the flag and the knob).
 * Used by: the test run.
 */
import { render, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Clay } from '@frameer/clay/clay';
import { hueOf } from '@/lib/hue';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { drawMailbox } from './drawMailbox';
import { MailboxPicture } from './index';
import { isToday, mailboxModel, mailboxWords } from './model';

const NOON = new Date(2026, 10, 1, 12, 0, 0);
const person = (patch = {}) => ({ linuxName: 'nina', role: 'member' as const, homeChangedAt: null as string | null, ...patch });

describe('mailboxModel', () => {
  it('raises the flag only for a change today in local time', () => {
    expect(isToday(new Date(2026, 10, 1, 0, 5).toISOString(), NOON)).toBe(true);
    expect(isToday(new Date(2026, 10, 1, 23, 55).toISOString(), NOON)).toBe(true);
    expect(isToday(new Date(2026, 9, 31, 23, 55).toISOString(), NOON)).toBe(false);
    expect(isToday(new Date(2026, 10, 2, 0, 5).toISOString(), NOON)).toBe(false);
    expect(isToday(null, NOON)).toBe(false);
    expect(isToday('garbage', NOON)).toBe(false);
  });
  it('uses the colour of the person and the knob of the admin', () => {
    const m = mailboxModel(person({ role: 'admin', homeChangedAt: NOON.toISOString() }), NOON);
    expect(m).toEqual({ flag: true, hue: hueOf('nina'), admin: true });
    expect(mailboxModel(person(), NOON)).toMatchObject({ flag: false, admin: false });
  });
  it('says the words under a box', () => {
    expect(mailboxWords({ role: 'admin' }, true)).toBe('Admin · new files today');
    expect(mailboxWords({ role: 'admin' }, false)).toBe('Admin');
    expect(mailboxWords({ role: 'member' }, false)).toBe('Shares');
  });
});

describe.each([false, true])('drawMailbox (dark: %s)', (dark) => {
  afterEach(() => vi.restoreAllMocks());
  it('draws still in its 92 by 110 box, at 375 px and reduced', () => {
    for (const m of [{ flag: true, hue: 'orange' as const, admin: true }, { flag: false, hue: 'blue' as const, admin: false }]) {
      expect(drawMailbox(fakeContext(), testFrame({ dark, w: 92, h: 110 }), m)).toBe(false);
      expect(drawMailbox(fakeContext(), testFrame({ dark, w: 375, h: 110, reduced: true }), m)).toBe(false);
    }
  });
  it('adds the knob for the admin only', () => {
    const sphere = vi.spyOn(Clay.prototype, 'sphere');
    drawMailbox(fakeContext(), testFrame({ dark, w: 92, h: 110 }), { flag: false, hue: 'blue', admin: false });
    const without = sphere.mock.calls.length;
    sphere.mockClear();
    drawMailbox(fakeContext(), testFrame({ dark, w: 92, h: 110 }), { flag: false, hue: 'blue', admin: true });
    expect(sphere.mock.calls.length).toBe(without + 1);
  });
});

describe('MailboxPicture', () => {
  it('is a 92 by 110 decoration that gets its canvas', async () => {
    const { container } = render(<MailboxPicture person={person()} />);
    const box = container.querySelector('[aria-hidden="true"]');
    expect(box).toHaveClass('h-[110px]', 'w-[92px]');
    await waitFor(() => expect(container.querySelector('canvas')).not.toBeNull());
  });
});
