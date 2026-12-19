/**
 * @file useRows.ts
 * @description What the Settings list editors share: the input class of a cell, the props of an editor, and `useRows`, which keeps the rows being typed and sends the complete ones when a row is committed.
 * Used by: ListEditors and FoldersEditor.
 */
import { useState } from 'react';
import { INPUT_CLASS } from '@/ui/fields';

export const CELL = `${INPUT_CLASS} h-8`;

export interface EditorProps<T> {
  service: string;
  rows: readonly T[];
  /** Sends the whole list; resolves with the problem in words, or null. */
  save: (rows: T[]) => Promise<string | null>;
}

/** Keeps the rows being typed; `commit` sends the complete ones. */
export function useRows<T>(initial: readonly T[], send: (rows: T[]) => Promise<string | null>) {
  const [rows, setRows] = useState<T[]>([...initial]);
  const [problem, setProblem] = useState<string | null>(null);
  const commit = (next: T[]) => void send(next).then(setProblem);
  const edit = (index: number, patch: Partial<T>) => setRows((r) => r.map((row, i) => (i === index ? { ...row, ...patch } : row)));
  const remove = (index: number) => {
    const next = rows.filter((_, i) => i !== index);
    setRows(next);
    commit(next);
  };
  return { rows, setRows, problem, commit, edit, remove };
}

