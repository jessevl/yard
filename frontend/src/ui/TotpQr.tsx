/**
 * @file TotpQr.tsx
 * @description The authenticator key for an admin (the first one at setup, others when they are added): the otpauth URL as a QR code (an SVG drawn in the browser, so the secret never leaves it for an image service) and the same key in groups of four for typing by hand. The QR keeps its black on white in both themes, because scanners need that contrast.
 * Used by: the setup's account step and the People screen.
 */
import { useEffect, useState } from 'react';
import QRCode from 'qrcode';
import { groupSecret } from '@/lib/totp';

export function TotpQr({ url, secret }: { url: string; secret: string }) {
  const [svg, setSvg] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    QRCode.toString(url, { type: 'svg', margin: 1, errorCorrectionLevel: 'M' })
      .then((markup) => live && setSvg(markup))
      .catch(() => live && setSvg(null));
    return () => {
      live = false;
    };
  }, [url]);

  return (
    <div className="flex flex-wrap items-center gap-5 rounded-[var(--radius-tree)] border border-[var(--line)] bg-[var(--paper-2)] p-4">
      <div className="h-[168px] w-[168px] flex-shrink-0 overflow-hidden rounded-[var(--radius-thumb)] bg-[var(--color-white)] p-1.5" data-testid="totp-qr">
        {svg ? <img src={`data:image/svg+xml;utf8,${encodeURIComponent(svg)}`} alt="QR code of your sign-in key, for an authenticator app" className="h-full w-full" /> : null}
      </div>
      <div className="flex min-w-[200px] flex-1 flex-col gap-2">
        <p className="text-sm font-semibold text-[var(--ink)]">Scan this with your authenticator app</p>
        <p className="text-[13px] text-[var(--ink-2)]">Any TOTP app works: 1Password, Bitwarden, Google Authenticator, Aegis. Or type the key:</p>
        <p className="flex flex-wrap gap-x-2 gap-y-1 font-mono text-[14px] font-medium tracking-[0.04em] text-[var(--ink)]" data-testid="totp-secret">
          <span className="sr-only">Key: {secret}</span>
          {groupSecret(secret).map((group, index) => (
            <span key={index} aria-hidden="true">
              {group}
            </span>
          ))}
        </p>
      </div>
    </div>
  );
}
