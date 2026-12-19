/**
 * @file dockerStore.ts
 * @description The Docker pages: each list as last read, the `system df` totals, the counts the Apps pane shows next to Containers, Images, Volumes and Networks, and what happens to a container the person acts on (start, stop, restart, recreate: running, the recreate job, the failure to show).
 * Used by: the Docker pages and the Apps pane.
 */
import { create } from 'zustand';
import { getDockerDF, getDockerPage, requestErrorMessage, runContainerAction, type ContainerAction, type DockerDF, type DockerKind, type DockerPages } from '@/api';

/** What the panel says about the last action on one container. */
export interface ContainerRun {
  action: ContainerAction;
  /** Set for recreate, which is a job; follow it with useJob. */
  jobId?: string;
  error?: string;
  done?: boolean;
}

interface DockerState {
  pages: Partial<DockerPages>;
  df: DockerDF | null;
  errors: Partial<Record<DockerKind | 'df', string>>;
  /** Keyed by container id. */
  runs: Record<string, ContainerRun>;
  /** Containers with an action request in flight (a recreate job is followed with useJob). */
  busy: Record<string, boolean>;
  load: (kind: DockerKind) => Promise<void>;
  loadDF: () => Promise<void>;
  /** Reads a list and the totals again, after something was removed or changed. */
  refresh: (kind: DockerKind) => Promise<void>;
  act: (id: string, action: ContainerAction) => Promise<void>;
  clearRun: (id: string) => void;
}

export const useDockerStore = create<DockerState>()((set, get) => ({
  pages: {},
  df: null,
  errors: {},
  runs: {},
  busy: {},

  load: async (kind) => {
    try {
      const page = await getDockerPage(kind);
      set((s) => ({ pages: { ...s.pages, [kind]: page }, errors: { ...s.errors, [kind]: undefined } }));
    } catch (error) {
      set((s) => ({ errors: { ...s.errors, [kind]: requestErrorMessage(error, 'Yard could not read this from Docker.') } }));
    }
  },

  loadDF: async () => {
    try {
      const df = await getDockerDF();
      set((s) => ({ df, errors: { ...s.errors, df: undefined } }));
    } catch (error) {
      set((s) => ({ errors: { ...s.errors, df: requestErrorMessage(error, 'Yard could not read Docker’s disk use.') } }));
    }
  },

  refresh: async (kind) => {
    await Promise.all([get().load(kind), get().loadDF()]);
  },

  act: async (id, action) => {
    set((s) => ({ busy: { ...s.busy, [id]: true }, runs: { ...s.runs, [id]: { action } } }));
    try {
      const result = await runContainerAction(id, action);
      set((s) => ({ runs: { ...s.runs, [id]: { action, jobId: result.jobId, done: !result.jobId } } }));
    } catch (error) {
      set((s) => ({ runs: { ...s.runs, [id]: { action, error: requestErrorMessage(error, 'Yard could not do that.') } } }));
    } finally {
      set((s) => ({ busy: { ...s.busy, [id]: false } }));
    }
    await get().refresh('containers');
  },

  clearRun: (id) =>
    set((s) => {
      const runs = { ...s.runs };
      delete runs[id];
      return { runs };
    }),
}));
