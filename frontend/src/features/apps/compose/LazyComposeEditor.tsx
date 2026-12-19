/**
 * @file LazyComposeEditor.tsx
 * @description The compose editor loaded on demand: CodeMirror is a few hundred kB and only these screens use it, so it is its own chunk and the main bundle does not grow. Until it arrives, the text shows in a plain read-only box so the page never jumps.
 * Used by: the New app page and the Compose tab.
 */
import { lazy, Suspense } from 'react';
import type { ComposeEditorProps } from './ComposeEditor';

const ComposeEditor = lazy(() => import('./ComposeEditor').then((m) => ({ default: m.ComposeEditor })));

export function LazyComposeEditor(props: ComposeEditorProps) {
  return (
    <Suspense
      fallback={
        <pre aria-label={props.label} className="min-h-[320px] overflow-auto rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-3 font-mono text-[12.5px] text-[var(--ink-2)]">
          {props.value || 'Loading the editor…'}
        </pre>
      }
    >
      <ComposeEditor {...props} />
    </Suspense>
  );
}
