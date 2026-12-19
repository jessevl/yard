/**
 * @file suiteIconId.ts
 * @description Which suite app (Harbour, Drift, Lighthouse, Reel) an id, a slug or an image names: the apps' slugs and ids, and their images under jessevl/. Everything else is not a suite app and keeps its initials.
 * Used by: AppIcon (ui/controls), PrebuiltRow and SuiteIcon's test.
 */

export type SuiteIconId = 'drift' | 'harbour' | 'lighthouse' | 'reel';

export function suiteIconId(app: { slug?: string; id?: string; image?: string }): SuiteIconId | null {
  for (const id of ['drift', 'harbour', 'lighthouse', 'reel'] as const) {
    if (app.slug === id || app.id === id || app.image?.includes(`jessevl/${id}`)) return id;
  }
  return null;
}
