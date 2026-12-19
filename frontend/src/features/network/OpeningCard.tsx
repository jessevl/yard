/**
 * @file OpeningCard.tsx
 * @description The one card of "Opening <name>": blue "Yard is on it" while Yard writes the name or gets the certificate, orange "Your turn" for what only the person can do. The router step shows the port to forward to this box's address, which router (a pointer to its setting), "Check again" (a check from the box; the answer is shown as it came, with the reminder that a no from inside is not proof) and a QR code to try from a phone on mobile data.
 * Used by: InternetPage.
 */
import { useState } from 'react';
import { requestErrorMessage, type PublicCheckResult, type PublicSteps, type Route } from '@/api';
import { Loader2, Send } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { useNetworkStore } from '@/stores/networkStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Pill, Tile } from '@/ui/homedomain/Stations';
import { ICON, nextFor } from './publicModel';
import { portHint, ROUTER_CHOICES, type RouterChoice } from './portHints';
import { PublicQr } from './PublicQr';

function RouterPicker({ ports, lan, steps }: { ports: readonly number[]; lan: string; steps: readonly string[] }) {
  const [router, setRouter] = useState<RouterChoice | null>(null);
  const hint = router ? portHint(router, ports, lan) : null;
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Which router?">
        <span className="text-[12.5px] text-[var(--ink-2)]">Which router?</span>
        {ROUTER_CHOICES.map((r) => (
          <Pill key={r} active={router === r} onClick={() => setRouter(router === r ? null : r)}>
            {r}
          </Pill>
        ))}
      </div>
      {hint ? (
        <p role="status" className="text-[12.5px] text-[var(--ink)]">
          {hint}
        </p>
      ) : null}
      {router === 'Other' ? (
        <ol className="flex list-decimal flex-col gap-1 pl-5 text-[12.5px] text-[var(--ink)]">
          {steps.map((step, index) => (
            <li key={index}>{step}</li>
          ))}
        </ol>
      ) : null}
    </div>
  );
}

export function OpeningCard({ route, steps }: { route: Route; steps: PublicSteps | null }) {
  const [checking, setChecking] = useState(false);
  const [result, setResult] = useState<PublicCheckResult | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [qr, setQr] = useState(false);
  const ports = steps?.ports ?? [443];
  const lan = steps?.lanAddresses[0] ?? '';
  const next = nextFor(route, ports);
  if (!next) return null;
  const you = next.who === 'you';
  const hue = you ? 'orange' : 'blue';
  const Icon = you ? ICON[next.id] : Loader2;

  const check = async () => {
    setChecking(true);
    setProblem(null);
    try {
      setResult(await useNetworkStore.getState().check(route.host));
    } catch (reason) {
      setProblem(requestErrorMessage(reason, 'Yard could not run the check.'));
    } finally {
      setChecking(false);
    }
  };

  return (
    <div className="flex items-start gap-3 rounded-2xl bg-[var(--paper-2)] p-3.5" data-todo={next.id} data-who={next.who}>
      <Tile hue={hue} size={36}>
        <Icon className={`h-[18px] w-[18px] ${you ? '' : 'animate-spin'}`} />
      </Tile>
      <div className="flex min-w-0 flex-1 flex-col gap-2.5">
        <div>
          <h4 className="text-[14px] font-[650] text-[var(--ink)]">{next.title}</h4>
          <p className="mt-0.5 text-[13px] text-[var(--ink-2)]">
            {next.id === 'router' && lan ? (
              <>
                Send TCP {ports.length > 1 ? 'ports' : 'port'} <b className="font-[600] text-[var(--ink)]">{ports.join(' and ')}</b> to <span className="font-mono text-[var(--ink)]">{lan}</span> (this box). {ports.length > 1 ? 'Port 80 is for names outside your home domain’s DNS.' : 'Port 80 isn’t needed.'}
              </>
            ) : (
              next.body
            )}
          </p>
        </div>
        {next.id === 'router' ? <RouterPicker ports={ports} lan={lan} steps={steps?.steps ?? []} /> : null}
        <div className="flex flex-wrap items-center gap-1.5">
          <button type="button" disabled={checking} onClick={() => void check()} className={you && next.id === 'router' ? CORAL_BUTTON : OUTLINE_BUTTON}>
            {checking ? 'Checking…' : 'Check again'}
          </button>
          <button type="button" aria-expanded={qr} onClick={() => setQr(!qr)} className={OUTLINE_BUTTON}>
            <LineIcon name="phone" size={14} />
            Try from my phone (QR)
          </button>
          <a href={`https://${route.host}/`} target="_blank" rel="noreferrer" className={OUTLINE_BUTTON}>
            <Send className="h-3.5 w-3.5" aria-hidden="true" />
            Open it here
          </a>
        </div>
        {result ? (
          <p role="status" className="text-[12.5px] text-[var(--ink)]" data-testid="check-result">
            {result.detail}
            {result.reachable !== 'yes' ? ' From inside your home a no is not proof: some routers cannot loop back. Try from your phone.' : ''}
          </p>
        ) : null}
        {problem ? (
          <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
            {problem}
          </p>
        ) : null}
        {qr ? <PublicQr host={route.host} /> : null}
      </div>
    </div>
  );
}
