/**
 * @file AppsSummary.tsx
 * @description The four tiles over the Apps list: how many apps run of all (with the ones restarting and stopped), the memory they use of the server's, the space they hold by kind (app data and files, from the storage map), and the updates ready with when the last check was. Every number comes from the apps list, the host summary, the storage map and the update checks; a tile whose source has not answered says so with a dash.
 * Used by: AppsPage.
 */
import type { App, StorageMap, UpdateState } from '@/api';
import { formatBytes, formatWhen } from '@/lib/format';
import { Big, StatTile } from '@/ui/Card';
import { Meter } from '@/ui/Meter';
import { SpaceBar } from '@/ui/space/SpaceBar';
import { SpaceLegend } from '@/ui/space/SpaceLegend';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { appsStorage, lastChecked } from './appSpace';

interface Props {
  /** Yard's own apps. */
  apps: readonly App[];
  memUsed: number;
  memTotal: number;
  map: StorageMap | null;
  states: Record<string, UpdateState | undefined>;
  updates: number;
}

function sizeParts(bytes: number): { value: string; unit: string } {
  const [value = '', unit = ''] = formatBytes(bytes).split(' ');
  return { value, unit };
}

export function AppsSummary({ apps, memUsed, memTotal, map, states, updates }: Props) {
  const running = apps.filter((a) => a.state === 'running').length;
  const restarting = apps.filter((a) => a.state === 'restarting').length;
  const stopped = apps.filter((a) => a.state === 'stopped').length;
  const storage = appsStorage(map, apps);
  const used = sizeParts(memUsed);
  const held = sizeParts(storage.used);
  const checked = lastChecked(states);
  const percent = memTotal > 0 ? (memUsed / memTotal) * 100 : 0;

  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4" data-testid="apps-summary">
      <StatTile
        kicker="Running"
        value={<Big value={String(running)} unit={`of ${apps.length}`} />}
        note={
          restarting > 0 || stopped > 0 ? (
            <span className="inline-flex flex-wrap items-center gap-x-2.5 gap-y-1">
              {restarting > 0 ? <StatusWord tone="warn">{restarting} restarting</StatusWord> : null}
              {stopped > 0 ? <span>{stopped} stopped</span> : null}
            </span>
          ) : (
            'Every app is running'
          )
        }
      />
      <StatTile kicker="Memory" value={<Big value={used.value} unit={memTotal > 0 ? `${used.unit} of ${formatBytes(memTotal)}` : used.unit} />}>
        {memTotal > 0 ? <Meter percent={percent} label={`Apps use ${Math.round(percent)} percent of the memory`} /> : null}
      </StatTile>
      <StatTile kicker="Storage" value={storage.used > 0 ? <Big value={held.value} unit={held.unit} /> : <Big value="—" />} note={storage.used > 0 ? undefined : map ? 'Nothing measured yet' : 'Reading where the data lives…'}>
        {storage.used > 0 ? (
          <>
            <SpaceBar segments={storage.segments} total={Math.max(storage.total, storage.used)} height={6} label="Space the apps hold" />
            <SpaceLegend segments={storage.segments} total={storage.total} />
          </>
        ) : null}
      </StatTile>
      <StatTile kicker="Updates" value={<Big value={String(updates)} unit="ready" />} note={checked ? `Checked ${formatWhen(checked)}` : 'Not checked yet'} />
    </div>
  );
}
