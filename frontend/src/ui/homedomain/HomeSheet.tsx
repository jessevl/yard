/**
 * @file HomeSheet.tsx
 * @description The sheet that sets up a home domain with three questions: (1) the domain, with its DNS provider found from the name servers; (2) access: the token, tested live before saving, with how many domains it can edit; (3) the sub-name, with the app addresses and three lines on what becomes visible and shared, then "Turn on". The same sheet opens from the Addresses page (to start, to replace the token, or to change the name) and from the first-run step. Only the owner reaches it.
 * Used by: AddressesBlock.
 */
import { useEffect, useMemo, useState } from 'react';
import { detectHomeProvider, requestErrorMessage, type HomeCredentials, type HomeDomainStatus, type HomeProvider } from '@/api';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useNetworkStore } from '@/stores/networkStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { SheetAccess } from './SheetAccess';
import { SheetDomain } from './SheetDomain';
import { SheetName } from './SheetName';
import { fullName, looksLikeDomain, previewApps, splitSaved, validSub } from './sheetModel';
import { useCredentialsTest } from './useCredentialsTest';

export type SheetStart = 0 | 1 | 2;
const DOTS = ['Domain', 'Access', 'Name'];

interface Props {
  providers: HomeProvider[];
  /** The saved setting when the person is changing it. */
  existing: HomeDomainStatus | null;
  start?: SheetStart;
  onClose: () => void;
}

export function HomeSheet({ providers, existing, start = 0, onClose }: Props) {
  const saved = existing?.configured ? splitSaved(existing.domain) : null;
  const [step, setStep] = useState<SheetStart>(start);
  const [domain, setDomain] = useState(saved?.apex ?? '');
  const [providerId, setProviderId] = useState(existing?.configured ? existing.provider : '');
  // What the name servers said, kept with the domain it was asked for.
  const [answer, setAnswer] = useState<{ apex: string; provider: string | null } | null>(null);
  const [creds, setCreds] = useState<HomeCredentials>({});
  const [replacing, setReplacing] = useState<Record<string, boolean>>({});
  const [sub, setSub] = useState(saved?.sub ?? 'home');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const { yardHost, routes, loaded } = useNetworkStore();

  useEffect(() => {
    if (!loaded) void useNetworkStore.getState().load();
  }, [loaded]);

  const apex = domain.trim().toLowerCase();
  const validDomain = looksLikeDomain(apex);
  const provider = providers.find((p) => p.id === providerId) ?? null;
  const keepsSaved = Boolean(existing?.configured && existing.credentialsSet && existing.provider === providerId);

  // Which provider hosts the DNS: asked a moment after typing stops. A server without the lookup answers null, and the tiles show.
  const asking = step === 0 && validDomain && answer?.apex !== apex;
  const detected = answer?.apex === apex ? answer.provider : null;
  useEffect(() => {
    if (step !== 0 || !validDomain) return;
    let live = true;
    const timer = setTimeout(() => {
      void detectHomeProvider(apex).then((found) => {
        if (!live) return;
        setAnswer({ apex, provider: found ? found.provider : null });
        if (found?.provider && providers.some((p) => p.id === found.provider)) setProviderId(found.provider);
      });
    }, 500);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [apex, validDomain, step, providers]);

  const valueOf = (name: string, fallback: string) => creds[name] ?? fallback;
  const credentialsReady = Boolean(
    provider &&
      provider.fields.every((f) => {
        if (f.optional) return true;
        if (f.secret && keepsSaved && !replacing[f.name]) return true;
        return valueOf(f.name, f.default).trim() !== '';
      }),
  );
  // Saved secrets go as empty: the server keeps the stored value while the provider is the same.
  const body = (): HomeCredentials => {
    const out: HomeCredentials = {};
    for (const f of provider?.fields ?? []) {
      if (f.secret && keepsSaved && !replacing[f.name]) out[f.name] = '';
      else out[f.name] = f.multiline ? valueOf(f.name, f.default) : valueOf(f.name, f.default).trim();
    }
    return out;
  };

  const testing = step === 1 && provider && credentialsReady && validDomain;
  const { state: test, test: runTest } = useCredentialsTest(testing && provider ? { provider: provider.id, credentials: body() } : null, provider?.label ?? '', apex, JSON.stringify([providerId, creds, replacing, apex]));

  const full = fullName(sub || 'home', apex);
  const apps = useMemo(() => previewApps(yardHost, routes, full), [yardHost, routes, full]);

  const canNext = step === 0 ? validDomain && provider !== null : step === 1 ? test.phase === 'ok' : validSub(sub);

  const next = async () => {
    if (!canNext || !provider) return;
    if (step < 2) {
      setStep((step + 1) as SheetStart);
      return;
    }
    setSaving(true);
    setError(null);
    try {
      await useHomeDomainStore.getState().save({ provider: provider.id, domain: full, credentials: body() });
      onClose();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not save the home domain.'));
    } finally {
      setSaving(false);
    }
  };

  const pickProvider = (id: string) => {
    if (id === providerId) return;
    setProviderId(id);
    setCreds({});
    setReplacing({});
  };

  const footer = (
    <>
      <button type="button" onClick={step === 0 || step === start ? onClose : () => setStep((step - 1) as SheetStart)} className={OUTLINE_BUTTON}>
        {step === 0 || step === start ? 'Cancel' : 'Back'}
      </button>
      <button type="submit" form="home-sheet" disabled={!canNext || saving} className={`${CORAL_BUTTON} disabled:border disabled:border-[var(--line-2)] disabled:bg-[var(--paper-3)] disabled:text-[var(--ink-2)] disabled:opacity-100`}>
        {step === 2 ? (saving ? 'Turning on…' : existing?.configured ? 'Save' : 'Turn on') : 'Next'}
      </button>
    </>
  );

  return (
    <Dialog title="Use my domain" onClose={onClose} footer={footer} size="lg">
      <form
        id="home-sheet"
        aria-label="Home domain setup"
        onSubmit={(event) => {
          event.preventDefault();
          void next();
        }}
        className="flex flex-col gap-4"
      >
        <ol className="flex gap-1.5 text-[12.5px]" aria-label="Questions">
          {DOTS.map((label, i) => (
            <li key={label} aria-current={i === step ? 'step' : undefined} className={`rounded-full px-3 py-1 font-medium ${i === step ? 'bg-[var(--coral-soft)] text-[var(--coral-ink)]' : i < step ? 'bg-[var(--paper-3)] text-[var(--ink)]' : 'bg-[var(--paper-2)] text-[var(--ink-2)]'}`}>
              {i + 1} · {label}
            </li>
          ))}
        </ol>
        {step === 0 ? <SheetDomain domain={domain} onDomain={setDomain} providers={providers} providerId={providerId} onProvider={pickProvider} detected={detected} asking={asking} valid={validDomain} /> : null}
        {step === 1 && provider ? <SheetAccess provider={provider} apex={apex} creds={creds} onCreds={setCreds} keepsSaved={keepsSaved} replacing={replacing} onReplace={(name) => setReplacing({ ...replacing, [name]: true })} test={test} onTest={() => void runTest()} /> : null}
        {step === 2 ? <SheetName sub={sub} onSub={setSub} apex={apex} apps={apps} valid={validSub(sub)} /> : null}
        <ErrorLine message={error} />
      </form>
    </Dialog>
  );
}
