/**
 * @file cpuTemperature.ts
 * @description The processor's temperature for the Hardware card: the host's reading, else the first sensor that names the package or the CPU, else the first sensor.
 * Used by: HardwareCards.
 */
import type { HostHardware, HostSample } from '@/api';

/** The CPU's temperature: the host's reading, else the first sensor that names the package or the CPU. */
export function cpuTemperature(sample: HostSample | null, hardware: HostHardware): number | null {
  if (sample?.temp != null) return sample.temp;
  const sensor = hardware.sensors.temps.find((t) => /package|tctl|cpu/i.test(`${t.label} ${t.chip}`)) ?? hardware.sensors.temps[0];
  return sensor ? sensor.value : null;
}

