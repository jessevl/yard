/**
 * @file ReachStep.tsx
 * @description Wizard step 4: how people reach Yard. The local name and HTTPS (starting the proxy and publishing `<host>.local`, with avahi installed by Yard the first time), the certificate to trust on each device, and optionally Tailscale. Continue starts the local name when nothing was set up yet, because the apps need it. Everything here is also on the Network page; this step only walks through it once.
 * Used by: SetupWizard.
 */
import { useCallback, useEffect, useState } from 'react';
import { Link } from '@tanstack/react-router';
import { Button } from '@frameer/components';
import { applyNetwork, downloadCaCertificate, getNetworkStatus, requestErrorMessage, type NetworkStatus } from '@/api';
import { Loader2 } from '@/icons/chrome';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { useWizardStore } from '@/stores/wizardStore';
import { FormError } from '@frameer/shell/AuthShell';
import { StatusChip } from '@/ui/StatusChip';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { AddressesBlock } from '@/ui/homedomain/AddressesBlock';
import { StepActions, StepFrame } from './StepFrame';

const POLL_MS = 3000;

function Block({ title, children, status }: { title: string; children: React.ReactNode; status?: React.ReactNode }) {
  return (
    <section className="flex max-w-[640px] flex-col gap-2.5 rounded-[var(--radius-list)] border border-[var(--line)] p-4" aria-label={title}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-[550] text-[var(--ink)]">{title}</h2>
        {status}
      </div>
      {children}
    </section>
  );
}

export function ReachStep({ onDone, onSkip }: { onDone: () => void; onSkip: () => void }) {
  const mark = useWizardStore((s) => s.mark);
  const [net, setNet] = useState<NetworkStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const ts = useTailscaleStore();
  const saved = useHomeDomainStore((h) => h.status?.configured === true);
  const savedHidesTrust = useHomeDomainStore((h) => h.status?.hideCATrust === true);
  const hideTrust = Boolean(net?.hideCATrust) || savedHidesTrust;

  const refresh = useCallback(async () => {
    try {
      setNet(await getNetworkStatus());
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not read the network status.'));
    }
  }, []);

  useEffect(() => {
    let live = true;
    getNetworkStatus()
      .then((status) => live && setNet(status))
      .catch((reason: unknown) => live && setError(requestErrorMessage(reason, 'Yard could not read the network status.')));
    void useTailscaleStore.getState().load();
    return () => {
      live = false;
    };
  }, []);

  // The avahi install takes a minute: keep reading until the names are up.
  const settingUp = net?.namesSetup.state === 'settingUp';
  useEffect(() => {
    if (!settingUp) return;
    const timer = setInterval(() => void refresh(), POLL_MS);
    return () => clearInterval(timer);
  }, [settingUp, refresh]);

  // A pending Tailscale sign-in moves on by itself once it was finished in the browser.
  const waitingForSignIn = ts.status?.state === 'NeedsLogin' && ts.authURL !== '';
  useEffect(() => (waitingForSignIn ? useTailscaleStore.getState().watchSignIn() : undefined), [waitingForSignIn]);

  const setUp = async (): Promise<boolean> => {
    setBusy(true);
    setError(null);
    let started = true;
    try {
      await applyNetwork();
    } catch (reason) {
      started = false;
      setError(requestErrorMessage(reason, 'Yard could not start the proxy.'));
    } finally {
      setBusy(false);
    }
    await refresh();
    return started;
  };

  const download = async () => {
    setError(null);
    try {
      const blob = await downloadCaCertificate();
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = 'yard-local-ca.crt';
      link.click();
      URL.revokeObjectURL(url);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'The certificate is not ready yet. Set up the local name first.'));
    }
  };

  const live = Boolean(net?.proxyRunning) && net?.namesSetup.state === 'ready';
  // Continue without the button still needs names for the apps: it starts them, and they get ready in the background.
  const untouched = net !== null && !live && !saved && net.namesSetup.state !== 'settingUp' && net.namesSetup.state !== 'failed';
  const next = async () => {
    if (untouched && !(await setUp())) return;
    await mark('reach', 'done');
    onDone();
  };
  const status =
    net?.namesSetup.state === 'failed'
      ? { tone: 'bad' as const, icon: 'alert' as const, label: 'Needs attention' }
      : live
        ? { tone: 'ok' as const, icon: 'check' as const, label: 'Ready' }
        : settingUp
          ? { tone: 'info' as const, icon: 'spin' as const, label: 'Setting up' }
          : { tone: 'neutral' as const, icon: 'stop' as const, label: 'Not set up' };

  return (
    <StepFrame
      title="Reaching Yard"
      intro="Choose how you open your apps: under a real domain name (recommended) or on local .local names. Tailscale is optional and reaches this server from anywhere."
    >
      <FormError message={error ?? (net?.namesSetup.state === 'failed' ? net.namesSetup.error : null) ?? (net?.error || null)} />
      <div className="max-w-[640px]">
        <AddressesBlock />
      </div>
      <p role="status" className="max-w-[640px] text-[13px] text-[var(--ink-2)]">
        {saved ? 'Your apps move to the new names at the last station.' : 'Until a domain is turned on, Yard uses local names. Their steps are below, and you can set a domain up any time under Network, Addresses.'}
      </p>
      <Block title="Local name and HTTPS" status={<StatusChip status={status} />}>
        <p className="text-[13px] text-[var(--ink-2)]">
          Yard starts its proxy and announces <b className="font-mono text-[var(--ink)]">{net?.yardHost ?? 'your server'}</b> on your network. The first time, it adds a small helper that makes the
          .local name work on your network.
        </p>
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="primary" onClick={() => void setUp()} disabled={busy || settingUp} aria-busy={busy}>
            {busy || settingUp ? (
              <>
                <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
                Setting up…
              </>
            ) : live ? (
              'Check again'
            ) : (
              'Set up local name'
            )}
          </Button>
        </div>
      </Block>
      {hideTrust ? null : (
        <Block title="Trust Yard on your devices">
          <p className="text-[13px] text-[var(--ink-2)]">HTTPS on .local names uses a certificate authority Yard made on this server. Devices show a warning until they trust its certificate once.</p>
          <div className="flex flex-wrap items-center gap-3">
            <Button type="button" variant="secondary" onClick={() => void download()} disabled={!live}>
              Download the certificate
            </Button>
            <Link to="/network/addresses" className="text-[13px] text-[var(--coral-ink)] underline">
              Steps for each device are under Network, Addresses
            </Link>
          </div>
        </Block>
      )}
      <Block title="Tailscale (optional)">
        {!ts.status ? (
          <p className="text-[13px] text-[var(--ink-2)]">Reading Tailscale…</p>
        ) : !ts.status.installed ? (
          <>
            <p className="text-[13px] text-[var(--ink-2)]">
              Tailscale reaches this server from your phone or laptop anywhere, without opening your router. Yard installs it from Tailscale’s own package repository.
            </p>
            {ts.busy || ts.job ? (
              <p role="status" className="text-[13px] text-[var(--ink)]">
                {ts.job?.message || 'Starting…'} {ts.job ? `${ts.job.progress}%` : ''}
              </p>
            ) : null}
            <div>
              <Button type="button" variant="secondary" onClick={() => void ts.install()} disabled={ts.busy}>
                {ts.busy ? 'Installing…' : 'Install Tailscale'}
              </Button>
            </div>
          </>
        ) : ts.status.state === 'NeedsLogin' ? (
          <>
            <p className="text-[13px] text-[var(--ink-2)]">Tailscale is installed. Sign in to add this server to your tailnet; this page moves on when you are done.</p>
            <div className="flex flex-wrap items-center gap-3">
              {ts.authURL ? (
                <a href={ts.authURL} target="_blank" rel="noreferrer" className="text-[13px] text-[var(--coral-ink)] underline">
                  Open the Tailscale sign-in
                </a>
              ) : (
                <Button type="button" variant="secondary" onClick={() => void ts.signIn()} disabled={ts.busy}>
                  Sign in to Tailscale
                </Button>
              )}
            </div>
          </>
        ) : (
          <StatusChip status={{ tone: 'ok', icon: 'check', label: ts.status.tailnet ? `Connected to ${ts.status.tailnet}` : 'Connected' }} />
        )}
        {ts.error ? (
          <p role="alert" className="text-[13px] text-[var(--ink)]">
            {ts.error}
          </p>
        ) : null}
      </Block>
      <StepActions onSkip={onSkip} onContinue={() => void next()} busy={busy} busyLabel="Setting up…" />
    </StepFrame>
  );
}
