/**
 * @file useGateWords.ts
 * @description The gate picture's model, whose light is green while every public certificate has more than 14 days left, orange under that, red when one is expired or missing, and the soonest certificate end in words (or why there is none).
 * Used by: InternetPage.
 */
import { parseTime } from '@/lib/format';
import { useNow } from '@/lib/useNow';
import { dayText, soonestExpiry, waysModel } from '@/pictures/network/model';
import { useNetworkStore } from '@/stores/networkStore';

/** The gate's picture model and the soonest public certificate end in words, or why there is none. */
export function useGateWords() {
  const { routes, certificates } = useNetworkStore();
  const now = useNow();
  const model = waysModel({ status: null, tailscale: null, routes, certificates, now });
  const soonest = soonestExpiry(certificates);
  const open = model.public === 'on';
  let words = 'No route is public, so there is no certificate to watch.';
  if (open && !certificates) words = 'Reading the certificates…';
  else if (open && !soonest) words = 'No certificate yet for the public routes.';
  else if (open && soonest) {
    const expired = parseTime(soonest.notAfter).getTime() <= now;
    words = `${expired ? 'Expired on' : 'Valid until'} ${dayText(soonest.notAfter)}${!expired && model.cert === 'bad' ? '. Another public route has no certificate.' : ''}`;
  }
  return { model, words };
}
