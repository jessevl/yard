/**
 * @file useNow.ts
 * @description The time as a value for render: read once when the component mounts and again every minute, so a certificate that ends or a day that turns shows up without a reload and render itself stays pure.
 * Used by: the Network gate, the reach card.
 */
import { useEffect, useState } from 'react';

export function useNow(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, []);
  return now;
}
