/**
 * @file CertificateDates.tsx
 * @description "Certificates": under a disclosure, each public name with the day its certificate runs out, or a word that it has none yet, so the dates stay reachable although the stations only say "renews by itself". Yard renews them; this only reads.
 * Used by: InternetPage.
 */
import type { Route } from '@/api';
import { dayText } from '@/pictures/network/model';
import { useNetworkStore } from '@/stores/networkStore';
import { More } from '@/ui/homedomain/More';

export function CertificateDates({ routes }: { routes: readonly Route[] }) {
  const certificates = useNetworkStore((s) => s.certificates);
  return (
    <More title="Certificates">
      <ul aria-label="Certificates" className="flex flex-col gap-1 text-[13px]">
        {routes.map((route) => {
          const cert = certificates?.find((c) => c.domain === route.host);
          const until = cert?.notAfter ? dayText(cert.notAfter) : '';
          const method = route.publicStatus?.certificate.method;
          return (
            <li key={route.id} className="flex flex-wrap gap-x-2">
              <span className="font-mono text-[var(--ink)]">{route.host}</span>
              <span>{certificates ? (until ? `Valid until ${until}${cert?.issuer ? ` · ${cert.issuer}` : ''}` : 'No certificate yet') : 'Reading…'}</span>
              {method ? <span>{method === 'dns-01' ? '· through DNS' : '· through port 80'}</span> : null}
            </li>
          );
        })}
      </ul>
    </More>
  );
}
