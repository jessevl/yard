/**
 * @file ThisDevice.tsx
 * @description "This device opens it": a check run from this browser against Yard's own name on the domain (so it covers DNS, the route and certificate trust where the person sits), run once when the card shows and again on "Check again". "Check my phone (QR)" shows a QR code of Yard's page on the domain: a phone that opens it passes the same check, at home or away. The page opened with `?check=1` says so on the phone.
 * Used by: AddressPlate.
 */
import { useEffect, useState } from 'react';
import { Check, AlertTriangle, Loader2, Monitor } from '@/icons/chrome';
import { checkThisDevice, phoneCheckUrl, type DeviceCheck } from '@/lib/deviceCheck';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { UrlQr } from '@/ui/UrlQr';

const SMALL = `${OUTLINE_BUTTON} !h-8`;

export function ThisDevice({ host }: { host: string }) {
  const [result, setResult] = useState<DeviceCheck | 'checking'>('checking');
  const [round, setRound] = useState(0);
  const [qr, setQr] = useState(false);
  // One check when the card shows, one more each time "Check again" bumps the round.
  useEffect(() => {
    let live = true;
    void checkThisDevice(host).then((answer) => live && setResult(answer));
    return () => {
      live = false;
    };
  }, [host, round]);
  const run = () => {
    setResult('checking');
    setRound((n) => n + 1);
  };

  const hue = result === 'ok' ? 'green' : result === 'failed' ? 'orange' : 'blue';
  const Icon = result === 'ok' ? Check : result === 'failed' ? AlertTriangle : Loader2;
  const phone = typeof location !== 'undefined' && new URLSearchParams(location.search).has('check') && location.hostname === host;
  return (
    <div className="flex items-start gap-3 rounded-2xl bg-[var(--paper-2)] p-3.5" data-testid="this-device" data-result={result}>
      <span aria-hidden="true" className="grid h-9 w-9 flex-shrink-0 place-items-center rounded-[12px]" style={{ background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` }}>
        <Icon className={`h-[18px] w-[18px] ${result === 'checking' ? 'animate-spin' : ''}`} />
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div>
          <h4 className="text-[14px] font-[650] text-[var(--ink)]">{phone ? 'This phone opens it' : result === 'failed' ? 'This device does not open it yet' : 'This device opens it'}</h4>
          <p role="status" className="mt-0.5 text-[13px] text-[var(--ink-2)]">
            {result === 'checking'
              ? `Opening ${host} from this browser…`
              : result === 'ok'
                ? phone
                  ? 'Name found and certificate trusted, checked here just now.'
                  : 'Name found and certificate trusted, checked from this browser just now.'
                : 'This browser could not open it. The router step or the certificate may still be waiting, or this device uses another DNS.'}
          </p>
        </div>
        <div className="flex flex-wrap gap-1.5">
          <button type="button" onClick={run} disabled={result === 'checking'} className={SMALL}>
            Check again
          </button>
          {phone ? null : (
            <button type="button" aria-expanded={qr} onClick={() => setQr(!qr)} className={SMALL}>
              <Monitor className="h-3.5 w-3.5" aria-hidden="true" />
              Check my phone (QR)
            </button>
          )}
        </div>
        {qr ? (
          <div className="flex flex-wrap items-start gap-3">
            <UrlQr url={phoneCheckUrl(host)} label={`QR code of ${host}, to open on a phone`} />
            <p className="max-w-[260px] text-[12.5px] text-[var(--ink-2)]">Scan it with your phone, at home or away. If the page opens, the phone passes the same check.</p>
          </div>
        ) : null}
      </div>
    </div>
  );
}
