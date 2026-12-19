/**
 * @file composeStore.ts
 * @description The draft behind the compose editor: the file or the single-container form, the answers to the file's variables, the latest analysis ("What Yard found"), and the deploy that follows. One draft at a time: the New app page and an app's Compose tab each reset it on entry. `analyze` runs after the person pauses typing; a late answer for an older text is dropped. Secrets typed here travel in the request and are never kept after a deploy starts.
 * Used by: the New app page, the Compose tab and the "What Yard found" panel.
 */
import { create } from 'zustand';
import { analysisOf, analyzeCompose, createApp, getCompose, requestErrorMessage, saveCompose, statusOf, type Analysis, type ContainerForm, type EnvEntry } from '@/api';
import { blankForm, buildEnv, cleanForm, foldersToCreate, unanswered, type EnvEdit } from '@/lib/composeDraft';

export type DraftMode = 'compose' | 'container';

export interface DeployRun {
  slug: string;
  jobId: string;
  /** The compose text that was sent, so a failure can mark its line. */
  compose: string;
}

interface ComposeState {
  mode: DraftMode;
  /** The app being edited; null for a new app. */
  slug: string | null;
  name: string;
  compose: string;
  /** The text the app's file had when it was loaded (editing), to tell whether anything changed. */
  saved: string;
  /** The compose file Yard wrote from the form (container mode). */
  formCompose: string;
  form: ContainerForm;
  /** Variables Yard already holds (editing), by name. */
  base: EnvEntry[];
  edits: Record<string, EnvEdit | undefined>;
  analysis: Analysis | null;
  analyzing: boolean;
  analyzeError: string | null;
  loading: boolean;
  loadError: string | null;
  submitting: boolean;
  submitError: string | null;
  deploy: DeployRun | null;
  /** A text the person has changed since the last analysis. */
  dirty: boolean;
  reset: () => void;
  loadApp: (slug: string) => Promise<void>;
  setMode: (mode: DraftMode) => void;
  setName: (name: string) => void;
  setCompose: (compose: string) => void;
  setForm: (form: ContainerForm) => void;
  editVariable: (name: string, edit: EnvEdit | null) => void;
  analyze: () => Promise<void>;
  submit: () => Promise<DeployRun | null>;
}

const EMPTY = {
  mode: 'compose' as DraftMode,
  slug: null,
  name: '',
  compose: '',
  saved: '',
  formCompose: '',
  form: blankForm(),
  base: [] as EnvEntry[],
  edits: {} as Record<string, EnvEdit | undefined>,
  analysis: null,
  analyzing: false,
  analyzeError: null,
  loading: false,
  loadError: null,
  submitting: false,
  submitError: null,
  deploy: null,
  dirty: false,
};

// The single-container form has no name field of its own: the App name above it names the container too.
function containerForm(s: Pick<ComposeState, 'form' | 'name'>): ContainerForm {
  return { ...cleanForm(s.form), name: s.form.name.trim() || s.name.trim() };
}

/** A container Yard cannot adopt, offered as a new app: the New app page takes it once when it opens. */
let pendingPrefill: { name: string; form: ContainerForm } | null = null;
export function prefillNewApp(draft: { name: string; form: ContainerForm }): void {
  pendingPrefill = draft;
}
export function takePrefill(): { name: string; form: ContainerForm } | null {
  const draft = pendingPrefill;
  pendingPrefill = null;
  return draft;
}

// The newest analysis request; an older one that answers late is ignored.
let analyzeSeq = 0;
let analyzeAbort: AbortController | null = null;

export const useComposeStore = create<ComposeState>()((set, get) => ({
  ...EMPTY,
  form: blankForm(),

  reset: () => {
    analyzeAbort?.abort();
    analyzeSeq += 1;
    set({ ...EMPTY, form: blankForm(), edits: {}, base: [] });
  },

  loadApp: async (slug) => {
    get().reset();
    set({ slug, loading: true });
    try {
      const file = await getCompose(slug);
      set({
        loading: false,
        compose: file.compose,
        saved: file.compose,
        name: file.app.name,
        analysis: file.analysis,
        base: file.env.map((e) => ({ name: e.name, value: e.value, secret: e.secret, generate: false, masked: e.masked })),
      });
    } catch (error) {
      set({ loading: false, loadError: requestErrorMessage(error, 'Yard could not read this app’s compose file.') });
    }
  },

  setMode: (mode) => {
    if (get().mode === mode) return;
    set({ mode, analysis: null, analyzeError: null, submitError: null, dirty: true });
  },
  // A new app's directory comes from its name, so the analysis (relative paths) follows the name.
  setName: (name) =>
    set((s) => ({
      name,
      dirty: s.slug === null && ((s.mode === 'compose' && s.compose.trim() !== '') || (s.mode === 'container' && s.form.image.trim() !== '')) ? true : s.dirty,
    })),
  setCompose: (compose) => set({ compose, dirty: true, submitError: null }),
  setForm: (form) => set({ form, dirty: true, submitError: null }),

  editVariable: (name, edit) => {
    set((s) => {
      const edits = { ...s.edits };
      if (edit) edits[name] = edit;
      else delete edits[name];
      return { edits };
    });
  },

  analyze: async () => {
    const s = get();
    const form = containerForm(s);
    const body = s.mode === 'compose' ? { compose: s.compose } : { container: form };
    if (s.mode === 'compose' && s.compose.trim() === '') {
      set({ analysis: null, analyzeError: null, analyzing: false, dirty: false });
      return;
    }
    if (s.mode === 'container' && (form.image.trim() === '' || form.name.trim() === '')) {
      set({ analysis: null, formCompose: '', analyzeError: null, analyzing: false, dirty: false });
      return;
    }
    analyzeAbort?.abort();
    const controller = new AbortController();
    analyzeAbort = controller;
    const seq = ++analyzeSeq;
    set({ analyzing: true, dirty: false });
    try {
      const answer = await analyzeCompose({ ...body, env: buildEnv(s.analysis, s.base, s.edits), slug: s.slug ?? undefined, name: s.slug ? undefined : s.name.trim() || undefined }, controller.signal);
      if (seq !== analyzeSeq) return;
      set({ analysis: answer.analysis, formCompose: s.mode === 'container' ? answer.compose : '', analyzing: false, analyzeError: null });
    } catch (error) {
      if (seq !== analyzeSeq) return;
      set({ analyzing: false, analyzeError: statusOf(error) === 0 && controller.signal.aborted ? null : requestErrorMessage(error, 'Yard could not check the file.') });
    }
  },

  submit: async () => {
    const s = get();
    if (s.submitting || !s.analysis) return null;
    if (unanswered(s.analysis, s.edits, s.base).length > 0) return null;
    set({ submitting: true, submitError: null });
    const env = buildEnv(s.analysis, s.base, s.edits);
    const folders = foldersToCreate(s.analysis);
    try {
      let result;
      let sent: string;
      if (s.slug) {
        result = await saveCompose(s.slug, { compose: s.compose, env, folders });
        sent = s.compose;
      } else {
        result = await createApp(s.mode === 'compose' ? { name: s.name.trim() || undefined, compose: s.compose, env, folders } : { name: s.name.trim() || undefined, container: containerForm(s), env, folders });
        sent = s.mode === 'compose' ? s.compose : s.formCompose;
      }
      const run: DeployRun = { slug: result.app.slug, jobId: result.job.id, compose: sent };
      // The values just sent are not kept: from here Yard holds them.
      set({ submitting: false, deploy: run, edits: {} });
      return run;
    } catch (error) {
      const refused = analysisOf(error);
      set({ submitting: false, submitError: requestErrorMessage(error, 'Yard could not deploy this app.'), ...(refused ? { analysis: refused } : {}) });
      return null;
    }
  },
}));
