/**
 * @file UrlQr.tsx
 * @description A URL as a QR code, drawn in the browser as an SVG (black on white in both themes, because scanners need that contrast), with the URL under it. Same `qrcode` library as the authenticator key.
 * Used by: ThisDevice.
 */
import { useEffect, useState } from 'react';
import QRCode from 'qrcode';

export function UrlQr({ url, label }: { url: string; label: string }) {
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
    <div className="flex max-w-[240px] flex-col items-start gap-1.5">
      <div className="h-[148px] w-[148px] overflow-hidden rounded-[var(--radius-thumb)] bg-[var(--color-white)] p-1.5" data-testid="url-qr">
        {svg ? <img src={`data:image/svg+xml;utf8,${encodeURIComponent(svg)}`} alt={label} className="h-full w-full" /> : null}
      </div>
      <span className="break-all font-mono text-[11.5px] text-[var(--ink-2)]">{url}</span>
    </div>
  );
}
