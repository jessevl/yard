/**
 * @file HardwarePage.tsx
 * @description Hardware, in Frameer's settings kit's page frame (the stage's width): the processor, memory, disks and graphics as statistics tiles, then cards for the processor, memory and graphics, the disks as rows with their jar and state, and the sensors with a tick gauge each, read only. The current use, load and memory split come from the host's readings, the jars from the storage map, the apps that use the graphics card from the apps' own `gpu` flag. A graphics card lists its /dev/dri nodes, which is what an app needs under `devices:` in its compose file; an NVIDIA card also says whether it is set up for apps, with the same action as Host › Compass.
 * Used by: the /host/hardware route.
 */
import { useEffect } from 'react';
import type { HostSample } from '@/api';
import { useTopic } from '@/lib/useTopic';
import { useStorageMap } from '@/lib/useStorageMap';
import { useAppsStore } from '@/stores/appsStore';
import { useDisksStore } from '@/stores/disksStore';
import { useHostStore } from '@/stores/hostStore';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { Note, StatTile, StatTiles, StatsGroup } from '@frameer/settings';
import { formatBytes } from '@/lib/format';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { GraphicsCard, MemoryCard, ProcessorCard } from './HardwareCards';
import { DisksSection, SensorsCard } from './HardwareDisks';
import { GraphicsDialogs } from './graphics/GraphicsParts';
import { useGraphics } from './graphics/useGraphics';

export function HardwarePage() {
  const { hardware, error, loadHardware } = useHostSystemStore();
  const sample = useHostStore((s) => s.current);
  const apps = useAppsStore((s) => s.list?.apps);
  const disks = useDisksStore((s) => s.list?.disks);
  const { map } = useStorageMap();
  const graphics = useGraphics();
  useTopic<HostSample>('metrics/host', (next) => useHostStore.getState().applySample(next));
  useEffect(() => {
    void loadHardware();
    void useHostStore.getState().load();
    void useAppsStore.getState().loadList();
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, [loadHardware]);

  return (
    <SettingsPage page={settingsPage('hardware')} wide testId="hardware-page">
      <ErrorLine message={error} />
      {!hardware ? (
        error ? null : <Note role="status">Reading the hardware…</Note>
      ) : (
        <>
          <StatsGroup title="At a glance" foot="What this server is made of. Read only." testId="hardware-stats">
            <StatTiles columns={4} label="Hardware at a glance">
              <StatTile line="cpu" label="Processor" value={`${hardware.cpu.cores} cores`} hint={`${hardware.cpu.threads} threads`} testId="stat-cpu" />
              <StatTile line="gauge" label="Memory" value={formatBytes(hardware.memory.total)} hint={hardware.memory.swapTotal > 0 ? `${formatBytes(hardware.memory.swapTotal)} swap` : 'No swap'} testId="stat-memory" />
              <StatTile line="drive" label="Disks" value={String(hardware.disks.length)} hint={formatBytes(hardware.disks.reduce((sum, d) => sum + d.size, 0))} testId="stat-disks" />
              <StatTile line="monitor" label="Graphics" value={String(hardware.gpus.length)} hint={hardware.gpus.length === 0 ? 'None found' : (hardware.gpus[0]?.vendor ?? '')} testId="stat-gpus" />
            </StatTiles>
          </StatsGroup>
          <div className="grid items-start gap-3.5" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))' }}>
            <ProcessorCard hardware={hardware} sample={sample} />
            <MemoryCard hardware={hardware} sample={sample} apps={apps ?? []} />
            {hardware.gpus.length === 0 ? (
              <section aria-label="Graphics" className="rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
                <h2 className="text-[15px] font-[650] text-[var(--ink)]">Graphics</h2>
                <p className="text-[12.5px] text-[var(--ink-2)]">No graphics card was found.</p>
              </section>
            ) : (
              hardware.gpus.map((gpu) => <GraphicsCard key={gpu.slot} gpu={gpu} apps={apps ?? []} nvidia={graphics} sample={sample} />)
            )}
          </div>
          <DisksSection hardware={hardware} disks={disks ?? []} map={map} />
          <SensorsCard sensors={hardware.sensors} />
        </>
      )}
      <GraphicsDialogs />
    </SettingsPage>
  );
}
