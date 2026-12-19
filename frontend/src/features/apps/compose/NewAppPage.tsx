/**
 * @file NewAppPage.tsx
 * @description New app: a name, the compose file in the editor (paste, upload, or start from a blank file) or the single-container form, "What Yard found" beside it, and Deploy. Deploy writes the files and starts a job whose progress and log replace the editor; a failure keeps the files, shows compose's message with its line and goes back to the file. "Plain Docker Compose" stays true: nothing here is Yard-only.
 * Used by: the /apps/new route.
 */
import { useEffect, useRef, useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import { Segmented, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { BLANK_COMPOSE, deployCheck, marksOf, unanswered } from '@/lib/composeDraft';
import { AppLink } from '@frameer/shell/AppLink';
import { StageCrumb } from '@frameer/shell/StageParts';
import { takePrefill, useComposeStore, type DraftMode } from '@/stores/composeStore';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { TextField } from '@/ui/fields';
import type { Reveal } from './ComposeEditor';
import { ContainerForm } from './ContainerForm';
import { DeployProgress } from './DeployProgress';
import { FoundPanel } from './FoundPanel';
import { LazyComposeEditor } from './LazyComposeEditor';
import { rememberMode } from './newAppMode';
import { useAnalysis } from './useAnalysis';

const MODES: readonly { value: DraftMode; label: string }[] = [
  { value: 'container', label: 'Single container' },
  { value: 'compose', label: 'Compose file' },
];

export function NewAppPage({ initialMode = 'compose' }: { initialMode?: DraftMode }) {
  const router = useRouter();
  const s = useComposeStore();
  const [reveal, setReveal] = useState<Reveal | null>(null);
  const upload = useRef<HTMLInputElement>(null);
  useAnalysis();

  useEffect(() => {
    useComposeStore.getState().reset();
    const prefill = takePrefill();
    useComposeStore.getState().setMode(prefill ? 'container' : initialMode);
    if (prefill) {
      useComposeStore.getState().setName(prefill.name);
      useComposeStore.getState().setForm(prefill.form);
    }
    return () => useComposeStore.getState().reset();
  }, [initialMode]);

  const missing = unanswered(s.analysis, s.edits, s.base);
  const check = deployCheck({ analysis: s.analysis, analyzing: s.analyzing, needsName: !s.analysis?.labels?.name, name: s.name, unanswered: missing, mode: s.mode, image: s.form.image });
  const shown = s.mode === 'compose' ? s.compose : s.formCompose;

  if (s.deploy) {
    const { slug, jobId, compose } = s.deploy;
    return (
      <Page testId="new-app">
        <StageCrumb label="New app" />
        <PageHeader title="New app" sub={s.mode === 'container' ? 'Yard downloads the image and starts the app.' : 'Plain Docker Compose, saved by Yard.'} />
        <DeployProgress
          jobId={jobId}
          compose={compose}
          title={`Deploying ${s.name.trim() || slug}`}
          slug={slug}
          onOpen={() => router.history.push(`/apps/${slug}`)}
          onBack={() => useComposeStore.setState({ deploy: null })}
        />
      </Page>
    );
  }

  const readFile = async (file: File | undefined) => {
    if (!file) return;
    useComposeStore.getState().setCompose(await file.text());
    useComposeStore.getState().setMode('compose');
    if (!s.name.trim()) useComposeStore.getState().setName(file.name.replace(/\.(ya?ml)$/i, '').replace(/^(docker-)?compose$/i, ''));
  };

  return (
    <Page testId="new-app">
      <StageCrumb label="New app" />
      <PageHeader
        title="New app"
        sub="Tell Yard what to run: give it a name and pick what to run. Yard keeps the app in its own folder, so you can always change it later, here or by hand."
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <AppLink href="/apps" className={OUTLINE_BUTTON}>
              Cancel
            </AppLink>
            <button type="button" className={CORAL_BUTTON} disabled={!check.ok || s.submitting} aria-describedby="deploy-reason" onClick={() => void useComposeStore.getState().submit()}>
              {s.submitting ? 'Starting…' : 'Deploy'}
            </button>
          </div>
        }
      />
      <p id="deploy-reason" className="-mt-2 text-[12.5px] text-[var(--ink-2)]" aria-live="polite">
        {check.ok ? '' : check.reason}
      </p>
      <ErrorLine message={s.submitError} />

      <div className="grid items-start gap-5 [grid-template-columns:repeat(auto-fit,minmax(min(100%,360px),1fr))]">
        <div className="flex min-w-0 flex-col gap-3 [grid-column:span_1]">
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[200px] flex-1">
              <TextField label="App name" value={s.name} placeholder={s.analysis?.labels?.name ?? 'Mealie'} onChange={(e) => s.setName(e.target.value)} help={s.analysis?.labels?.name ? 'Leave empty to use the name in the file.' : undefined} />
            </div>
            <Segmented label="How to describe the app" options={MODES} value={s.mode} onChange={(mode) => {
                rememberMode(mode);
                s.setMode(mode);
              }} />
          </div>

          {s.mode === 'compose' ? (
            <>
              <div className="flex flex-wrap gap-2">
                <input ref={upload} type="file" accept=".yml,.yaml,text/yaml" className="sr-only" tabIndex={-1} aria-label="Compose file to upload" onChange={(e) => void readFile(e.target.files?.[0])} />
                <button type="button" className={OUTLINE_BUTTON} onClick={() => upload.current?.click()}>
                  Upload file
                </button>
                {s.compose.trim() === '' ? (
                  <button type="button" className={OUTLINE_BUTTON} onClick={() => s.setCompose(BLANK_COMPOSE)}>
                    Start from a blank file
                  </button>
                ) : null}
              </div>
              <LazyComposeEditor value={s.compose} onChange={s.setCompose} marks={marksOf(s.analysis)} label="compose.yml" revealLine={reveal} />
              <p className="text-[12.5px] text-[var(--ink-2)]">Tab moves on to the next control; Enter keeps the indentation.</p>
            </>
          ) : (
            <>
              <ContainerForm form={s.form} onChange={s.setForm} />
              {shown ? (
                <details className="rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-2.5">
                  <summary className="cursor-pointer text-[13px] font-medium text-[var(--ink)]">The compose file Yard will write</summary>
                  <div className="mt-2">
                    <LazyComposeEditor value={shown} readOnly label="compose.yml Yard will write" />
                  </div>
                </details>
              ) : null}
            </>
          )}
        </div>

        <FoundPanel analysis={s.analysis} analyzing={s.analyzing} analyzeError={s.analyzeError} edits={s.edits} base={s.base} onEdit={s.editVariable} onReveal={(line) => setReveal({ line })} form={s.mode === 'container'} />
      </div>
    </Page>
  );
}
