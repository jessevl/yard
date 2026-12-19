/**
 * @file composeHighlight.ts
 * @description YAML syntax colours for the compose editor. Every colour is a Frameer token (the named hues' "ink" step, which is the text colour of each hue in both themes, or --ink-2), so there is no new hex and both themes keep at least 4.5:1 against the editor's paper. Colour is a hint only: keys are also weighted, comments are italic, so structure never relies on hue alone.
 * Used by: ComposeEditor.
 */
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { tags } from '@lezer/highlight';

export const COMPOSE_HIGHLIGHT = HighlightStyle.define([
  { tag: tags.definition(tags.propertyName), color: 'var(--hue-blue-ink)', fontWeight: '600' },
  { tag: tags.string, color: 'var(--hue-green-ink)' },
  { tag: tags.special(tags.string), color: 'var(--hue-orange-ink)' },
  { tag: [tags.labelName, tags.attributeValue], color: 'var(--hue-purple-ink)' },
  { tag: tags.typeName, color: 'var(--hue-teal-ink)' },
  { tag: [tags.keyword, tags.meta], color: 'var(--hue-brown-ink)' },
  { tag: tags.lineComment, color: 'var(--ink-2)', fontStyle: 'italic' },
  { tag: [tags.separator, tags.punctuation, tags.squareBracket, tags.brace], color: 'var(--ink-2)' },
]);

export const composeHighlighting = syntaxHighlighting(COMPOSE_HIGHLIGHT);
