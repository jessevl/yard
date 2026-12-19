/**
 * @file draft.ts
 * @description The pure parts of the compose editor: turning an analysis into marks for the editor's lines, building the `.env` list the server wants from what the person typed and what Yard already holds, deciding whether Deploy may be pressed, and finding the line a failed deploy points at. Pure so each rule is tested without a browser.
 * Used by: the compose store, the editor and the "What Yard found" panel.
 */
import type { Analysis, AnalysisVariable, ContainerForm, EnvEntry } from '@/api';

export type MarkSeverity = 'error' | 'warning';

export interface Mark {
  /** 1-based line of the compose text. */
  line: number;
  severity: MarkSeverity;
  message: string;
}

/** What the person did to one variable: typed a value, or asked for a random one. */
export interface EnvEdit {
  value: string;
  generate: boolean;
}

/** Errors and warnings that name a line, errors first. Issues without a line only show in the panel. */
export function marksOf(analysis: Analysis | null): Mark[] {
  if (!analysis) return [];
  const marks: Mark[] = [];
  for (const issue of analysis.errors) if (issue.line) marks.push({ line: issue.line, severity: 'error', message: issue.message });
  for (const issue of analysis.warnings) if (issue.line) marks.push({ line: issue.line, severity: 'warning', message: issue.message });
  return marks;
}

/** The variables the person still has to answer: missing, with neither a typed value nor a generate request. */
export function unanswered(analysis: Analysis | null, edits: Readonly<Record<string, EnvEdit | undefined>>, base: readonly EnvEntry[]): AnalysisVariable[] {
  if (!analysis) return [];
  return analysis.variables.filter((v) => {
    if (v.status !== 'missing') return false;
    const edit = edits[v.name];
    if (edit && (edit.generate || edit.value !== '')) return false;
    return !base.some((entry) => entry.name === v.name && (entry.masked || entry.value !== ''));
  });
}

/**
 * The whole variable list for create and save. Entries Yard already has stay (a masked secret goes back masked, so its value never leaves the server); edits replace them; a variable the file no longer mentions is dropped.
 */
export function buildEnv(analysis: Analysis | null, base: readonly EnvEntry[], edits: Readonly<Record<string, EnvEdit | undefined>>): EnvEntry[] {
  if (!analysis) return [];
  const out: EnvEntry[] = [];
  for (const variable of analysis.variables) {
    const edit = edits[variable.name];
    const held = base.find((entry) => entry.name === variable.name);
    if (edit && (edit.generate || edit.value !== '')) {
      out.push({ name: variable.name, value: edit.generate ? '' : edit.value, secret: variable.secret, generate: edit.generate, masked: false });
    } else if (held) {
      out.push(held);
    }
  }
  return out;
}

/** Folders the server may create, as the paths the request lists. */
export function foldersToCreate(analysis: Analysis | null): string[] {
  return analysis?.folders.filter((f) => f.create && f.kind === 'folder').map((f) => f.path) ?? [];
}

export interface DeployCheck {
  ok: boolean;
  /** Why Deploy is off, in words; empty when ok. */
  reason: string;
}

/** Deploy needs a name (new apps), a file without errors, and every missing variable answered. */
export function deployCheck(input: { analysis: Analysis | null; analyzing: boolean; needsName: boolean; name: string; unanswered: readonly AnalysisVariable[]; mode?: 'compose' | 'container'; image?: string }): DeployCheck {
  const form = input.mode === 'container';
  if (input.needsName && input.name.trim() === '') return { ok: false, reason: 'Give the app a name.' };
  if (!input.analysis) {
    if (!form) return { ok: false, reason: input.analyzing ? 'Yard is reading the file.' : 'Add a compose file first.' };
    if ((input.image ?? '').trim() === '') return { ok: false, reason: 'Fill in the image to run.' };
    return { ok: false, reason: input.analyzing ? 'Yard is checking the form.' : 'Yard is checking the form; one moment.' };
  }
  if (!input.analysis.valid || input.analysis.errors.length > 0) return { ok: false, reason: form ? 'Fix the problems listed beside the form first.' : 'Fix the errors in the file first.' };
  if (input.unanswered.length > 0) return { ok: false, reason: `${input.unanswered[0]?.name} needs a value.` };
  return { ok: true, reason: '' };
}

/** A failed deploy's error ends with " (compose.yml, line N)" when compose pointed at a line. */
export function errorLine(message: string): number | null {
  const found = /\(compose\.ya?ml, line (\d+)\)/.exec(message);
  return found?.[1] ? Number(found[1]) : null;
}

/** The error without its " (compose.yml, line N)" tail, for the headline. */
export function errorText(message: string): string {
  return message.replace(/\s*\(compose\.ya?ml, line \d+\)\s*$/, '').trim();
}

/** A blank single-container form with the choices the server defaults to. */
/**
 * The form as it is sent: rows nobody filled in (an untouched port, folder or variable row) are left out, so an empty row never
 * becomes "Port 0:0". A row with only one side filled in stays, and the server names what is missing.
 */
export function cleanForm(form: ContainerForm): ContainerForm {
  return {
    ...form,
    ports: form.ports.filter((p) => p.host > 0 || p.container > 0),
    folders: form.folders.filter((f) => f.path.trim() !== '' || f.target.trim() !== ''),
    env: form.env.filter((e) => e.name.trim() !== '' || e.value !== ''),
  };
}

export function blankForm(): ContainerForm {
  return { name: '', image: '', ports: [], folders: [], env: [], restart: 'unless-stopped', gpu: false, devices: [] };
}

/** A compose file to start from when the person picks "blank". */
export const BLANK_COMPOSE = `# Plain Docker Compose. Yard keeps it as compose.yml and it stays valid outside Yard.
services:
  app:
    image: nginx:1.27
    restart: unless-stopped
    ports:
      - "8080:80"
`;
