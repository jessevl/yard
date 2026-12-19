/**
 * @file composeHighlight.test.ts
 * @description The compose editor's syntax colours use Frameer tokens only (no hex), and the YAML parser gives them something to colour.
 */
import { highlightTree } from '@lezer/highlight';
import { yamlLanguage } from '@codemirror/lang-yaml';
import { describe, expect, it } from 'vitest';
import { COMPOSE_HIGHLIGHT } from './composeHighlight';

describe('compose highlight', () => {
  it('colours only through CSS variables', () => {
    const colours = COMPOSE_HIGHLIGHT.specs.map((s) => s.color);
    expect(colours.length).toBeGreaterThan(5);
    for (const colour of colours) expect(colour).toMatch(/^var\(--[a-z0-9-]+\)$/);
  });

  it('marks keys, strings and comments of a compose file', () => {
    const doc = 'services:\n  web:\n    image: "nginx:1"  # pinned\n';
    const tree = yamlLanguage.parser.parse(doc);
    const seen: string[] = [];
    highlightTree(tree, COMPOSE_HIGHLIGHT, (from, to, classes) => seen.push(`${doc.slice(from, to)}|${classes}`));
    const text = seen.map((s) => s.split('|')[0]);
    expect(text).toContain('services');
    expect(text).toContain('"nginx:1"');
    expect(text).toContain('# pinned');
  });
});
