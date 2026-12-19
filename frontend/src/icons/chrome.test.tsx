/**
 * @file chrome.test.tsx
 * @description Yard's icons are Drift line drawings: every export of icons/chrome renders a `LineIcon` (no Lucide geometry is left), takes its button's color, ignores the stroke a caller asks for, every part that moves in Yard's own drawings has a rule in Frameer's motion.css or styles/yard-motion.css, and Yard's own drawings are only the ones no other app needs, under names Frameer's set does not use.
 * Used by: the test run.
 */
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import * as Icons from './chrome';
import { LineIcon } from './LineIcon';
import { allLineNames } from '@frameer/icons/line';
import { PAGES, SECTIONS } from '@/shell/sections';
import { YARD_LINE } from './yardLine';

const exported = Object.entries(Icons).filter((entry): entry is [string, Icons.YardIcon] => /^[A-Z]/.test(entry[0]));

describe('icons/chrome', () => {
  it('draws every export as a Drift line drawing', () => {
    expect(exported.length).toBeGreaterThan(40);
    const { container } = render(<>{exported.map(([name, Icon]) => <Icon key={name} className="h-4 w-4" />)}</>);
    const svgs = [...container.querySelectorAll('svg')];
    expect(svgs).toHaveLength(exported.length);
    expect(svgs.filter((svg) => !svg.hasAttribute('data-line'))).toEqual([]);
    expect(container.querySelector('.lucide')).toBeNull();
  });

  it('takes the button color and the caller class, whatever stroke is asked for', () => {
    const { container } = render(<Icons.Plus strokeWidth={3} className="h-5 w-5" aria-hidden="true" />);
    const svg = container.querySelector('svg');
    expect(svg).toHaveClass('gi-line', 'gi-inherit', 'h-5', 'w-5');
    expect(svg).toHaveAttribute('data-line', 'plus');
    expect(svg?.innerHTML).not.toContain('stroke-width="3"');
  });

  it('names an icon that carries a label', () => {
    const { getByRole } = render(<Icons.HardDrive aria-label="Disk" />);
    expect(getByRole('img', { name: 'Disk' })).toHaveAttribute('data-line', 'mydrive');
  });
});

describe("Yard's own drawings", () => {
  const css = readFileSync('frameer/src/styles/motion.css', 'utf8') + readFileSync('src/styles/yard-motion.css', 'utf8');
  /** The classes of the groups a drawing moves (`<g class="lift">`), not the kit's own paint classes. */
  const MOVING = /<g class=["']([^"']+)["']/g;

  it('gives every moving part a rule', () => {
    const missing: string[] = [];
    for (const name of Object.keys(YARD_LINE) as (keyof typeof YARD_LINE)[]) {
      const { container, unmount } = render(<LineIcon name={name} />);
      for (const [, classes] of container.innerHTML.matchAll(MOVING)) {
        for (const cls of (classes ?? '').split(/\s+/).filter(Boolean)) {
          if (!new RegExp(`\\.${cls}\\b`).test(css)) missing.push(`${name}: ${cls}`);
        }
      }
      unmount();
    }
    expect(missing).toEqual([]);
  });

  it('never take a name of Frameer\'s set, so a drawing Frameer\'s chrome shows is never replaced', () => {
    const frameer = new Set<string>(allLineNames());
    expect(Object.keys(YARD_LINE).filter((name) => frameer.has(name))).toEqual([]);
  });

  it('are only the ones Yard alone needs: every section and page draws the set, but Move', () => {
    const own = new Set<string>(Object.keys(YARD_LINE));
    const lines = [...Object.values(PAGES), ...SECTIONS].map((def) => def.line);
    expect(lines.filter((line) => own.has(line))).toEqual(['move']);
  });
});
