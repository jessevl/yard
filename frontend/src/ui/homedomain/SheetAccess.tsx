/**
 * @file SheetAccess.tsx
 * @description Question 2 of the sheet: let Yard edit the domain's DNS. Where to make the token (steps and a link to the provider), the credential fields (secrets as password fields; a saved one shows "Saved, Replace"), and the live test result: accepted, or the provider's own words; plus how many domains the token can edit, with the hint to limit it to this one. The token is stored sealed on the box.
 * Used by: HomeSheet.
 */
import type { HomeProvider } from '@/api';
import { AlertTriangle, Check, ExternalLink, KeyRound, Loader2 } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { stepsOf } from './homeDomainModel';
import { TOKEN_PAGE } from './sheetModel';
import type { TestState } from './useCredentialsTest';

const AREA =
  'w-full min-h-[96px] rounded-xl border border-[var(--line-2)] bg-[var(--paper)] px-3 py-2 font-mono text-xs text-[var(--ink)] focus-visible:border-[var(--coral)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

interface Props {
  provider: HomeProvider;
  apex: string;
  creds: Record<string, string>;
  onCreds: (next: Record<string, string>) => void;
  keepsSaved: boolean;
  replacing: Record<string, boolean>;
  onReplace: (name: string) => void;
  test: TestState;
  onTest: () => void;
}

function Result({ test, provider, apex, onTest }: { test: TestState; provider: HomeProvider; apex: string; onTest: () => void }) {
  if (test.phase === 'testing')
    return (
      <p role="status" className="flex items-center gap-2 text-[13px] text-[var(--ink-2)]">
        <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
        Asking {provider.label}…
      </p>
    );
  if (test.phase === 'failed')
    return (
      <div role="alert" className="flex flex-wrap items-start gap-2 rounded-2xl p-3 text-[13px]" style={{ background: 'var(--hue-red-fill)', color: 'var(--hue-red-ink)' }}>
        <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
        <span className="min-w-0 flex-1">{test.message}</span>
        <button type="button" onClick={onTest} className={OUTLINE_BUTTON}>
          Test again
        </button>
      </div>
    );
  if (test.phase !== 'ok') return null;
  return (
    <>
      <p role="status" className="flex items-start gap-2 rounded-2xl p-3 text-[13px]" style={{ background: 'var(--hue-green-fill)', color: 'var(--hue-green-ink)' }}>
        <Check className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
        <span>
          {provider.label} accepted it: Yard wrote and removed a test record in {apex}.
        </span>
      </p>
      {test.count !== null && test.count > 1 ? (
        <div className="flex items-start gap-2.5 rounded-2xl p-3 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }} data-testid="token-scope">
          <KeyRound className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
          <p>
            This token can edit <b>{test.count} domains</b>. Yard only touches {apex}. If {provider.label} lets you, limit the token to this domain.
          </p>
        </div>
      ) : null}
    </>
  );
}

export function SheetAccess({ provider, apex, creds, onCreds, keepsSaved, replacing, onReplace, test, onTest }: Props) {
  const steps = stepsOf(provider);
  const page = TOKEN_PAGE[provider.id];
  const valueOf = (name: string, fallback: string) => creds[name] ?? fallback;
  return (
    <div className="flex flex-col gap-4">
      <div>
        <h3 className="mb-1.5 text-[15px] font-[650] text-[var(--ink)]">Let Yard edit {apex}’s DNS</h3>
        {steps.length > 0 ? (
          <ol className="flex list-decimal flex-col gap-1 rounded-2xl bg-[var(--paper-2)] py-3 pl-8 pr-3.5 text-[13px] text-[var(--ink)]" aria-label={`Where to get the ${provider.label} token`}>
            {steps.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ol>
        ) : (
          <p className="text-[13px] text-[var(--ink-2)]">Create an access token in {provider.label} that can edit DNS, and paste it here.</p>
        )}
      </div>
      {page ? (
        <div>
          <a href={page} target="_blank" rel="noreferrer" className={OUTLINE_BUTTON}>
            <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
            Open {provider.label}
          </a>
        </div>
      ) : null}
      <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(240px,1fr))]">
        {provider.fields.map((f) =>
          f.secret && keepsSaved && !replacing[f.name] ? (
            <div key={f.name} className="flex min-w-0 flex-col gap-1.5">
              <span className="text-[12.5px] font-[550] text-[var(--ink)]">{f.label}</span>
              <div className="flex h-[38px] items-center gap-2 rounded-xl bg-[var(--paper-2)] px-3 text-[13px] text-[var(--ink-2)]">
                <Check className="h-4 w-4" aria-hidden="true" />
                <span className="flex-1">Saved</span>
                <button type="button" aria-label={`Replace ${f.label}`} onClick={() => onReplace(f.name)} className="rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                  Replace
                </button>
              </div>
            </div>
          ) : f.multiline ? (
            <div key={f.name} className="flex min-w-0 flex-col gap-1.5 sm:col-span-2">
              <label htmlFor={`hd-${f.name}`} className="text-[12.5px] font-[550] text-[var(--ink)]">
                {f.label}
              </label>
              <textarea id={`hd-${f.name}`} value={valueOf(f.name, f.default)} onChange={(e) => onCreds({ ...creds, [f.name]: e.target.value })} spellCheck={false} autoComplete="off" className={AREA} />
              {f.help ? <p className="text-xs text-[var(--ink-2)]">{f.help}</p> : null}
            </div>
          ) : (
            <TextField
              key={f.name}
              label={f.optional ? `${f.label} (optional)` : f.label}
              type={f.secret ? 'password' : 'text'}
              autoComplete={f.secret ? 'new-password' : 'off'}
              autoCapitalize="none"
              spellCheck={false}
              help={f.help}
              value={valueOf(f.name, f.default)}
              onChange={(e) => onCreds({ ...creds, [f.name]: e.target.value })}
            />
          ),
        )}
      </div>
      <Result test={test} provider={provider} apex={apex} onTest={onTest} />
      <p className="text-[12.5px] text-[var(--ink-2)]">Stored sealed on this box. Only you can replace or remove it.</p>
    </div>
  );
}
