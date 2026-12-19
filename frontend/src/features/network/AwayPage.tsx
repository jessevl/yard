/**
 * @file AwayPage.tsx
 * @description Away from home, for Tailscale: the clay tunnel heads it. Not set up, three stations (install, sign in, share this box) with the one action that is next (install is a job with its progress; sign in goes through the link Tailscale gives). Set up, one card: the name that works away, the devices, and "Only this box is shared" with one line on who in the tailnet can reach what (every route answers on the tailnet; the lock on a route decides who gets in). Sign out and the certificate for Yard's own `.ts.net` name sit under the menu and Details. Per-app `.ts.net` names do not exist (a tailnet issues one certificate per machine).
 * Used by: NetworkPage.
 */
import { useEffect, useState } from 'react';
import { Spinner } from '@frameer/components/ui/Spinner';
import { ExternalLink } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { WayPicture } from '@/pictures/network';
import { waysModel } from '@/pictures/network/model';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { RowMenu } from '@/ui/RowMenu';
import { StatusChip } from '@/ui/StatusChip';
import { More } from '@/ui/homedomain/More';
import { StationRow } from '@/ui/homedomain/Stations';
import { Devices } from './AwayDevices';
import { awayStations, isConnected } from './awayModel';

const CARD = 'flex flex-col gap-4 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4';

function Progress() {
  const { job, busy } = useTailscaleStore();
  if (!busy && !job) return null;
  return (
    <div role="status" aria-label="Install progress" className="flex flex-col gap-1.5 text-[13px] text-[var(--ink)]">
      <div className="flex items-center gap-2">
        {busy ? <Spinner size={16} /> : null}
        <span>{job?.message || 'Starting…'}</span>
        <span className="text-[var(--ink-2)]">{job ? `${job.progress}%` : ''}</span>
      </div>
      <progress aria-label="Install progress" value={job?.progress ?? 0} max={100} className="h-1.5 w-full" />
    </div>
  );
}

/** The next step of a box that is not connected yet, as one button. */
function NextStep({ installed }: { installed: boolean }) {
  const { authURL, busy, install, signIn, watchSignIn } = useTailscaleStore();
  const waiting = authURL !== '';
  useEffect(() => (waiting ? watchSignIn() : undefined), [waiting, watchSignIn]);
  if (!installed)
    return (
      <div className="flex flex-wrap items-center gap-3">
        <button type="button" disabled={busy} onClick={() => void install()} className={CORAL_BUTTON}>
          {busy ? 'Installing…' : 'Install Tailscale'}
        </button>
        <span className="text-[13px] text-[var(--ink-2)]">Free for personal use. Works on Ubuntu and Debian.</span>
      </div>
    );
  return waiting ? (
    <div className="flex flex-wrap items-center gap-3">
      <a href={authURL} target="_blank" rel="noopener noreferrer" className={CORAL_BUTTON}>
        Open the sign-in page
        <ExternalLink className="h-4 w-4" aria-hidden="true" />
      </a>
      <span role="status" className="text-[13px] text-[var(--ink-2)]">
        Waiting for you to sign in…
      </span>
    </div>
  ) : (
    <div className="flex flex-wrap items-center gap-3">
      <button type="button" disabled={busy} onClick={() => void signIn()} className={CORAL_BUTTON}>
        {busy ? 'Starting…' : 'Sign in to Tailscale'}
      </button>
      <span className="text-[13px] text-[var(--ink-2)]">Use the account of your tailnet and approve this box. This page moves on by itself.</span>
    </div>
  );
}

function NotSetUp({ domain }: { domain: string }) {
  const { status } = useTailscaleStore();
  const stations = awayStations(status, useHomeDomainStore.getState().status);
  const model = waysModel({ status: null, tailscale: null, routes: [], certificates: null, now: 0 });
  return (
    <section aria-label="Set up Away from home" className={`${CARD} sm:flex-row sm:items-center`}>
      <div className="flex min-w-0 flex-1 flex-col gap-3.5">
        <div>
          <h2 className="text-[20px] font-[650] tracking-[-0.01em] text-[var(--ink)]">{domain ? `Use ${domain} anywhere` : 'Reach your apps from anywhere'}</h2>
          <p className="mt-1 text-[14px] text-[var(--ink-2)]">Tailscale links your own devices to this box. Nothing opens on your router.</p>
        </div>
        <StationRow stations={stations} label="Steps" />
        <Progress />
        <NextStep installed={Boolean(status?.installed) && status?.state !== 'NotInstalled'} />
      </div>
      <WayPicture way="tailnet" model={model} className="!h-[112px] !w-[144px] self-center" />
    </section>
  );
}

function SetUp({ domain }: { domain: string }) {
  const { status, busy, signOut, getCertificate } = useTailscaleStore();
  const home = useHomeDomainStore((s) => s.status);
  const [confirm, setConfirm] = useState(false);
  if (!status) return null;
  const online = status.devices.filter((d) => d.online).length;
  const worksAway = Boolean(home?.configured && home.tailscale.approved);
  const model = waysModel({ status: null, tailscale: { state: 'Running' }, routes: [], certificates: null, now: 0 });
  return (
    <section aria-label="Away from home" className={CARD}>
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2">
        <WayPicture way="tailnet" model={model} />
        <div className="min-w-[9rem] flex-1">
          <h2 className="break-words text-[18px] font-[650] text-[var(--ink)]">{worksAway && domain ? `${domain} works away` : 'Connected to your tailnet'}</h2>
          <p className="text-[13px] text-[var(--ink-2)]">
            {online} of {status.devices.length} devices online{status.tailnet ? ` · tailnet ${status.tailnet}` : ''}
          </p>
        </div>
        <StatusChip status={{ tone: 'ok', icon: 'check', label: 'Only this box is shared' }} />
        <RowMenu label="Tailscale actions" items={[...(status.https && !status.certReady ? [{ label: 'Get the certificate', onSelect: () => void getCertificate() }] : []), { label: 'Sign out of Tailscale…', danger: true, onSelect: () => setConfirm(true) }]} />
      </div>
      {confirm ? (
        <div role="alertdialog" aria-label="Sign out of Tailscale" className="flex flex-wrap items-center gap-2 rounded-2xl bg-[var(--paper-2)] p-3 text-[13px]">
          <span className="flex-1 text-[var(--ink)]">Devices on your tailnet will no longer reach this box.</span>
          <button type="button" disabled={busy} onClick={() => void signOut().then(() => setConfirm(false))} className={OUTLINE_BUTTON}>
            Yes, sign out
          </button>
          <button type="button" onClick={() => setConfirm(false)} className={OUTLINE_BUTTON}>
            Cancel
          </button>
        </div>
      ) : null}
      {status.devices.length > 0 ? <Devices devices={status.devices} /> : <p className="text-[13px] text-[var(--ink-2)]">No devices are listed.</p>}
      <p className="flex items-start gap-1.5 text-[12.5px] text-[var(--ink-2)]">
        <LineIcon name="info" size={14} className="mt-0.5 flex-shrink-0" />
        Every device in your tailnet can reach your routes. The lock on a route decides who gets in.
      </p>
      <More title="Details">
        <p>
          Yard also answers on <span className="font-mono text-xs text-[var(--ink)]">{status.name || 'its tailnet name'}</span>{' '}
          {status.https ? (status.certReady ? '(certificate in place).' : '(allowed by your tailnet, no certificate yet).') : '(HTTPS is not turned on for your tailnet: turn it on on the DNS page of the Tailscale admin console).'} Devices are added and removed in the Tailscale admin. Apps do not get names of their own on .ts.net.
        </p>
      </More>
    </section>
  );
}

export function AwayPage() {
  const { status, error, load } = useTailscaleStore();
  const home = useHomeDomainStore((s) => s.status);
  useEffect(() => {
    void load();
    void useHomeDomainStore.getState().refresh();
  }, [load]);
  const domain = home?.configured ? home.domain : '';
  return (
    <div className="flex max-w-[860px] flex-col gap-3">
      <ErrorLine message={error} />
      {!status ? <p className="text-[13px] text-[var(--ink-2)]">Reading Tailscale…</p> : isConnected(status) ? <SetUp domain={domain} /> : <NotSetUp domain={domain} />}
    </div>
  );
}
