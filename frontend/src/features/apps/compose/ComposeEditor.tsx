/**
 * @file ComposeEditor.tsx
 * @description The compose file's editor: CodeMirror 6 with YAML, line numbers, and Yard's checks drawn on the lines they name, errors in red and warnings in orange, each also readable in the gutter marker's tooltip and listed in the "What Yard found" panel (so colour is never the only signal). Tab leaves the editor (no keyboard trap); Enter keeps the indentation.
 * This module is loaded on demand (see LazyComposeEditor) so CodeMirror stays out of the main bundle. Colours come from Frameer's tokens through CSS variables, so both themes work.
 * Used by: the New app page and the Compose tab, through LazyComposeEditor.
 */
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
import { indentOnInput } from '@codemirror/language';
import { lintGutter, setDiagnostics, type Diagnostic } from '@codemirror/lint';
import { EditorState } from '@codemirror/state';
import { drawSelection, EditorView, highlightActiveLine, highlightActiveLineGutter, keymap, lineNumbers } from '@codemirror/view';
import { yaml } from '@codemirror/lang-yaml';
import { useEffect, useRef } from 'react';
import type { Mark } from '@/lib/composeDraft';
import { composeHighlighting } from './composeHighlight';

/** A request to show a line; a new object (even for the same line) scrolls there again. */
export interface Reveal {
  line: number;
}

export interface ComposeEditorProps {
  value: string;
  onChange?: (value: string) => void;
  marks?: readonly Mark[];
  readOnly?: boolean;
  label: string;
  /** Scrolls to and selects a 1-based line whenever a new request arrives. */
  revealLine?: Reveal | null;
}

const THEME = EditorView.theme({
  '&': { fontSize: '12.5px', color: 'var(--ink)', backgroundColor: 'var(--paper)', borderRadius: 'var(--radius-list)', border: '1px solid var(--line)', minHeight: '320px', maxHeight: '620px' },
  '&.cm-focused': { outline: '2px solid var(--coral-line)' },
  '.cm-scroller': { fontFamily: 'var(--font-mono, ui-monospace, monospace)', lineHeight: '1.6', overflow: 'auto' },
  '.cm-content': { caretColor: 'var(--ink)', padding: '10px 0' },
  '.cm-cursor': { borderLeftColor: 'var(--ink)' },
  '.cm-gutters': { backgroundColor: 'var(--paper-2)', color: 'var(--ink-2)', border: 'none', borderRight: '1px solid var(--line)' },
  '.cm-activeLine': { backgroundColor: 'var(--hover)' },
  '.cm-activeLineGutter': { backgroundColor: 'var(--hover)', color: 'var(--ink)' },
  '.cm-selectionBackground, &.cm-focused .cm-selectionBackground': { backgroundColor: 'var(--active)' },
  '.cm-lintRange-error': { backgroundImage: 'none', textDecoration: 'underline wavy var(--hue-red-ink)', textUnderlineOffset: '3px' },
  '.cm-lintRange-warning': { backgroundImage: 'none', textDecoration: 'underline wavy var(--hue-orange-ink)', textUnderlineOffset: '3px' },
  '.cm-tooltip': { backgroundColor: 'var(--paper)', color: 'var(--ink)', border: '1px solid var(--line-2)', borderRadius: '10px' },
  '.cm-diagnostic': { padding: '4px 8px', fontFamily: 'inherit' },
});

function diagnostics(state: EditorState, marks: readonly Mark[]): Diagnostic[] {
  const out: Diagnostic[] = [];
  for (const mark of marks) {
    if (mark.line < 1 || mark.line > state.doc.lines) continue;
    const line = state.doc.line(mark.line);
    out.push({ from: line.from, to: Math.max(line.to, line.from), severity: mark.severity, message: mark.message });
  }
  return out;
}

export function ComposeEditor({ value, onChange, marks = [], readOnly = false, label, revealLine = null }: ComposeEditorProps) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const change = useRef(onChange);
  const latestMarks = useRef(marks);
  useEffect(() => {
    change.current = onChange;
    latestMarks.current = marks;
  });

  useEffect(() => {
    if (!host.current) return;
    const editor = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: value,
        extensions: [
          lineNumbers(),
          highlightActiveLineGutter(),
          highlightActiveLine(),
          drawSelection(),
          history(),
          indentOnInput(),
          yaml(),
          composeHighlighting,
          lintGutter(),
          keymap.of([...defaultKeymap, ...historyKeymap]),
          EditorView.lineWrapping,
          EditorState.readOnly.of(readOnly),
          EditorView.editable.of(!readOnly),
          // The accessible name of the text area, read out when it takes focus.
          EditorView.contentAttributes.of({ 'aria-label': label, 'aria-multiline': 'true' }),
          THEME,
          EditorView.updateListener.of((update) => {
            if (update.docChanged) change.current?.(update.state.doc.toString());
          }),
        ],
      }),
    });
    view.current = editor;
    editor.dispatch(setDiagnostics(editor.state, diagnostics(editor.state, latestMarks.current)));
    return () => {
      editor.destroy();
      view.current = null;
    };
    // The editor is built once; value, marks and reveal are pushed in by the effects below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [readOnly, label]);

  // A value that changed outside (upload, switching apps) replaces the document; typing already matches it.
  useEffect(() => {
    const editor = view.current;
    if (!editor || editor.state.doc.toString() === value) return;
    editor.dispatch({ changes: { from: 0, to: editor.state.doc.length, insert: value } });
  }, [value]);

  useEffect(() => {
    const editor = view.current;
    if (!editor) return;
    editor.dispatch(setDiagnostics(editor.state, diagnostics(editor.state, marks)));
  }, [marks, value]);

  useEffect(() => {
    const editor = view.current;
    if (!editor || !revealLine || revealLine.line < 1 || revealLine.line > editor.state.doc.lines) return;
    const line = editor.state.doc.line(revealLine.line);
    editor.dispatch({ selection: { anchor: line.from, head: line.to }, effects: EditorView.scrollIntoView(line.from, { y: 'center' }) });
  }, [revealLine]);

  return <div ref={host} data-testid="compose-editor" />;
}
