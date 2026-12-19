/**
 * @file empty.test.tsx
 * @description Tests of Yard's empty-state pictures: every scene draws at all three slot sizes in light and dark and stays still, the provider maps kinds to pictures (and leaves Frameer's own art for the rest), and a page's dashed scene overrides the root.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import * as containerModule from '../kit/container';
import { fakeContext, testFrame } from '../kit/test/fakeContext';
import { drawEmpty, type EmptySceneName, type EmptySize } from './drawEmpty';
import { EmptyScene, YardEmptyPictures } from './index';

const SCENES: EmptySceneName[] = ['folder', 'search', 'quiet', 'clear', 'mail', 'apps', 'backups', 'people'];
const SIZES: Array<[EmptySize, number, number]> = [['full', 168, 120], ['panel', 128, 92], ['compact', 88, 64]];

describe('drawEmpty', () => {
  for (const dark of [false, true]) {
    for (const scene of SCENES) {
      it(`draws ${scene} at every size (${dark ? 'dark' : 'light'}) and returns false`, () => {
        for (const [size, w, h] of SIZES) {
          const c = fakeContext();
          expect(() => drawEmpty(c, testFrame({ dark, w, h }), scene, size)).not.toThrow();
          expect(drawEmpty(c, testFrame({ dark, w, h, reduced: true }), scene, size)).toBe(false);
          expect(Object.keys(c.calls).length).toBeGreaterThan(0);
        }
      });
    }
  }

  it('stacks exactly three containers for "clear" and none for the dashed scenes', () => {
    const spy = vi.spyOn(containerModule, 'container');
    drawEmpty(fakeContext(), testFrame(), 'clear', 'full');
    expect(spy).toHaveBeenCalledTimes(3);
    spy.mockClear();
    drawEmpty(fakeContext(), testFrame(), 'apps', 'full');
    drawEmpty(fakeContext(), testFrame(), 'folder', 'full');
    expect(spy).not.toHaveBeenCalled();
    spy.mockRestore();
  });

  it('dashes the three bays of the apps scene', () => {
    const c = fakeContext();
    drawEmpty(c, testFrame(), 'apps', 'full');
    expect(c.calls.setLineDash).toBeGreaterThanOrEqual(3);
  });
});

describe('YardEmptyPictures', () => {
  it.each(['folder', 'search', 'recent', 'activity', 'clear', 'shared'] as const)('gives %s a clay picture in the slot', async (kind) => {
    const { container } = render(
      <YardEmptyPictures>
        <EmptyState kind={kind} title="Nothing here">
          Words.
        </EmptyState>
      </YardEmptyPictures>,
    );
    const slot = container.querySelector('[data-empty-own]');
    expect(slot).not.toBeNull();
    expect(slot?.querySelector('[aria-hidden="true"]')).not.toBeNull();
    expect(screen.getByText('Nothing here')).toBeInTheDocument();
    await vi.waitFor(() => expect(slot?.querySelector('canvas')).not.toBeNull());
  });

  it('keeps the Frameer art for a kind it has no scene for', () => {
    const { container } = render(
      <YardEmptyPictures>
        <EmptyState kind="trash" title="Empty trash">
          Words.
        </EmptyState>
      </YardEmptyPictures>,
    );
    expect(container.querySelector('[data-empty-own]')).toBeNull();
    expect(container.querySelector('svg')).not.toBeNull();
  });
});

describe('EmptyScene', () => {
  it('overrides the root picture of every kind with its own scene', async () => {
    const { container } = render(
      <YardEmptyPictures>
        <EmptyScene scene="people">
          <EmptyState kind="trash" size="panel" title="Only you so far">
          Words.
        </EmptyState>
        </EmptyScene>
      </YardEmptyPictures>,
    );
    const slot = container.querySelector('[data-empty-own]');
    expect(slot).not.toBeNull();
    await vi.waitFor(() => expect(slot?.querySelector('canvas')).not.toBeNull());
  });

  it('with no scene leaves the root pictures alone', () => {
    const { container } = render(
      <YardEmptyPictures>
        <EmptyScene scene={null}>
          <EmptyState kind="search" title="No match">
          Words.
        </EmptyState>
        </EmptyScene>
      </YardEmptyPictures>,
    );
    expect(container.querySelector('[data-empty-own]')).not.toBeNull();
  });
});
