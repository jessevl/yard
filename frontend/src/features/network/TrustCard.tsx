/**
 * @file TrustCard.tsx
 * @description "Trust Yard on your devices": Yard's own certificate authority signs the HTTPS of `.local` names, so each device has to trust its root once. Shows the certificate (valid dates and SHA-256 fingerprint, to compare on the device), the download, and the steps for the device in the person's hand. The file is only the certificate, never a key.
 * Used by: DomainsTab.
 */
import { useEffect, useState } from 'react';
import { downloadCaCertificate, getCaInfo, requestErrorMessage, type CaInfo } from '@/api';
import { ArrowDown } from '@/icons/chrome';
import { Card, CardHeader } from '@/ui/Card';
import { CORAL_BUTTON, Segmented } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { guessPlatform } from './platform';

function day(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });
}

export function TrustCard({ bare = false }: { bare?: boolean } = {}) {
  const [info, setInfo] = useState<CaInfo | null>(null);
  const [notReady, setNotReady] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [platform, setPlatform] = useState(() => guessPlatform(typeof navigator === 'undefined' ? '' : navigator.userAgent));

  useEffect(() => {
    getCaInfo()
      .then(setInfo)
      // 503 until Caddy has made the authority: that is not a failure, it is a state to explain.
      .catch((reason: unknown) => setNotReady(requestErrorMessage(reason, 'Yard could not read its certificate authority.')));
  }, []);

  const download = async () => {
    setError(null);
    try {
      const blob = await downloadCaCertificate();
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = info?.certificate.file ?? 'yard-local-ca.crt';
      link.click();
      URL.revokeObjectURL(url);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not download the certificate.'));
    }
  };

  const steps = info?.platforms.find((p) => p.id === platform) ?? info?.platforms[0];
  return (
    <Card label="Trust Yard on your devices" bare={bare}>
      <CardHeader title="Trust Yard on your devices" meta="Once per device" />
      <p className="text-[13px] text-[var(--ink-2)]">
        Install Yard’s certificate once per device to open .local names without a warning.
      </p>
      {notReady ? <p className="text-[13px] text-[var(--ink-2)]">{notReady}</p> : null}
      {info ? (
        <>
          <dl className="grid gap-x-4 gap-y-1 text-[13px] [grid-template-columns:auto_minmax(0,1fr)]">
            <dt className="text-[var(--ink-2)]">Name</dt>
            <dd className="text-[var(--ink)]">{info.certificate.subject}</dd>
            <dt className="text-[var(--ink-2)]">Valid</dt>
            <dd className="text-[var(--ink)]">
              {day(info.certificate.notBefore)} to {day(info.certificate.notAfter)}
            </dd>
            <dt className="text-[var(--ink-2)]">SHA-256</dt>
            <dd className="break-all font-mono text-xs text-[var(--ink)]">{info.certificate.sha256}</dd>
          </dl>
          <div>
            <button type="button" onClick={() => void download()} className={CORAL_BUTTON}>
              <ArrowDown className="h-4 w-4" aria-hidden="true" />
              Download certificate
            </button>
          </div>
          <ErrorLine message={error} />
          <Segmented label="Device" value={steps?.id ?? platform} onChange={setPlatform} options={info.platforms.map((p) => ({ value: p.id, label: p.name }))} />
          {steps ? (
            <ol aria-label={`Steps for ${steps.name}`} className="flex list-decimal flex-col gap-1.5 pl-5 text-[13.5px] text-[var(--ink)]">
              {steps.steps.map((step, index) => (
                <li key={index}>{step}</li>
              ))}
            </ol>
          ) : null}
        </>
      ) : null}
    </Card>
  );
}
