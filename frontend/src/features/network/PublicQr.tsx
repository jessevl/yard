/**
 * @file PublicQr.tsx
 * @description "Try from my phone": the QR code of https://<public name>/ for a phone on mobile data, which is the honest test (a check from inside the home can fail on routers that cannot loop back). Drawn in the browser as an SVG, black on white in both themes so scanners can read it.
 * Used by: OpeningCard.
 */
import { useEffect, useState } from 'react';
import QRCode from 'qrcode';

export function PublicQr({ host }: { host: string }) {
  const [svg, setSvg] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    QRCode.toString(`https://${host}/`, { type: 'svg', margin: 1, errorCorrectionLevel: 'M' })
      .then((markup) => live && setSvg(markup))
      .catch(() => live && setSvg(null));
    return () => {
      live = false;
    };
  }, [host]);
  return (
    <div className="flex flex-wrap items-center gap-4 rounded-2xl border border-[var(--line)] bg-[var(--paper)] p-3.5" data-testid="public-qr">
      <div className="h-[140px] w-[140px] flex-shrink-0 overflow-hidden rounded-[var(--radius-thumb)] bg-[var(--color-white)] p-1.5">
        {svg ? <img src={`data:image/svg+xml;utf8,${encodeURIComponent(svg)}`} alt={`QR code of https://${host}/`} className="h-full w-full" /> : null}
      </div>
      <div className="flex min-w-[180px] flex-1 flex-col gap-1.5 text-[13px] text-[var(--ink-2)]">
        <p className="font-[600] text-[var(--ink)]">Open it on your phone, off Wi-Fi</p>
        <p>Turn Wi-Fi off, then scan this. If the page opens, the internet reaches your home.</p>
        <p>
          Some routers cannot loop back, so a “no” from this box is not proof. A phone on mobile data is.
        </p>
      </div>
    </div>
  );
}
