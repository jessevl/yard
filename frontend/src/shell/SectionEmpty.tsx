/**
 * @file SectionEmpty.tsx
 * @description What a page shows while Yard has nothing to put on it: Frameer's EmptyState (Drift's) with a picture that fits the page and honest copy from sections.ts.
 * Used by: the section routes and the Overview page.
 */
import type { ReactNode } from 'react';
import { EmptyState, type EmptyKind } from '@frameer/components/ui/EmptyState';
import { EmptyScene } from '@/pictures/empty';
import { PAGES, type PageId } from './sections';

/** The picture of a page; the ones not listed show the folder. */
const KIND: Partial<Record<PageId, EmptyKind>> = { alerts: 'clear', updates: 'clear', activity: 'activity', resources: 'activity' };

/** Pages whose first things have a dashed "what is coming" scene. */
const SCENE: Partial<Record<PageId, 'apps' | 'backups' | 'people'>> = { apps: 'apps', backups: 'backups', people: 'people' };

export function SectionEmpty({ page, children }: { page: PageId; children?: ReactNode }) {
  const def = PAGES[page];
  const state = (
    <EmptyState kind={KIND[page] ?? 'folder'} title={def.empty.title}>
      {def.empty.description}
    </EmptyState>
  );
  const scene = SCENE[page];
  return (
    <div className="flex min-h-full flex-col items-center justify-center px-6 py-10" data-testid={`empty-${page}`}>
      {scene ? <EmptyScene scene={scene}>{state}</EmptyScene> : state}
      {children}
    </div>
  );
}
