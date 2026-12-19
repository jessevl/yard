/**
 * @file ComposeTab.tsx
 * @description App detail's Compose tab: the app's compose.yml in the same editor and the same "What Yard found" as a new app, with Save and redeploy. Saving writes the files and starts a redeploy job (`up -d --wait --remove-orphans`) whose progress replaces the editor; secrets Yard already holds stay masked and are sent back untouched. Apps Yard did not start, and apps whose file lives elsewhere, are not editable here.
 * Used by: AppDetailPage.
 */
import { useEffect, useState } from 'react';
import type { App } from '@/api';
import { NotInYard } from '../NotInYard';
import { marksOf } from '@/lib/composeDraft';
import { useComposeStore } from '@/stores/composeStore';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { SaveBar } from './SaveBar';
import type { Reveal } from './ComposeEditor';
import { DeployProgress } from './DeployProgress';
import { FoundPanel } from './FoundPanel';
import { LazyComposeEditor } from './LazyComposeEditor';
import { useAnalysis } from './useAnalysis';

export function ComposeTab({ app }: { app: App }) {
  const { slug, name } = app;
  const s = useComposeStore();
  const [reveal, setReveal] = useState<Reveal | null>(null);
  useAnalysis();

  useEffect(() => {
    void useComposeStore.getState().loadApp(slug);
    return () => useComposeStore.getState().reset();
  }, [slug]);
  if (s.slug !== slug || s.loading) {
    return (
      <EmptyState kind="search" size="compact">
        Reading the compose file…
      </EmptyState>
    );
  }
  if (s.loadError) return <NotInYard app={app} what="compose file" />;

  if (s.deploy) {
    const { jobId, compose } = s.deploy;
    const back = () => {
      void useComposeStore.getState().loadApp(slug);
    };
    return <DeployProgress jobId={jobId} compose={compose} title={`Redeploying ${name}`} slug={slug} onOpen={back} onBack={() => useComposeStore.setState({ deploy: null })} />;
  }

  return (
    <div className="flex flex-col gap-4" data-testid="compose-tab">
      <SaveBar name={name} intro="Plain Docker Compose, saved as compose.yml in the app’s folder. Saving redeploys the app; containers whose settings did not change are left alone." />
      <div className="grid items-start gap-5 [grid-template-columns:repeat(auto-fit,minmax(min(100%,360px),1fr))]">
        <div className="flex min-w-0 flex-col gap-2">
          <LazyComposeEditor value={s.compose} onChange={s.setCompose} marks={marksOf(s.analysis)} label={`compose.yml of ${name}`} revealLine={reveal} />
          <p className="text-[12.5px] text-[var(--ink-2)]">Tab moves on to the next control; Enter keeps the indentation.</p>
        </div>
        <FoundPanel analysis={s.analysis} analyzing={s.analyzing} analyzeError={s.analyzeError} edits={s.edits} base={s.base} onEdit={s.editVariable} onReveal={(line) => setReveal({ line })} />
      </div>
    </div>
  );
}
