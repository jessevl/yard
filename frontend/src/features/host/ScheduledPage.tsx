/**
 * @file ScheduledPage.tsx
 * @description Scheduled tasks (Host › Tools), from Frameer's settings kit: how many timers are on and which runs next, then one read-only list of everything Yard runs on a timer, grouped (Host, Backups, Always on), each a row with when it runs and its next run that leads to the page where it is changed. Nothing is edited here, so there is one place to change each schedule.
 * Used by: the /host/scheduled route.
 */
import { useEffect } from 'react';
import { Group, Row, StatTile, StatTiles, StatsGroup } from '@frameer/settings';
import { formatDateTime } from '@/lib/format';
import { useBackupsStore } from '@/stores/backupsStore';
import { useDisksStore } from '@/stores/disksStore';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { scheduledRows, type ScheduledRow } from './scheduledText';

const GROUPS: ScheduledRow['group'][] = ['Host', 'Backups', 'Always on'];
const LINES: Record<ScheduledRow['group'], 'server' | 'archive' | 'repeat'> = { Host: 'server', Backups: 'archive', 'Always on': 'repeat' };

export function ScheduledPage() {
  const updates = useHostUpdatesStore((s) => s.data?.settings ?? null);
  const power = useHostSystemStore((s) => s.power?.schedule ?? null);
  const overview = useBackupsStore((s) => s.overview);
  const disks = useDisksStore((s) => s.list?.disks);
  const hostError = useHostSystemStore((s) => s.error);
  const backupsError = useBackupsStore((s) => s.error);
  useEffect(() => {
    void useHostUpdatesStore.getState().load();
    void useHostSystemStore.getState().loadPower();
    void useBackupsStore.getState().load();
    void useDisksStore.getState().load();
  }, []);
  const rows = scheduledRows({ updates, power, jobs: overview?.jobs ?? [], disks });
  const on = rows.filter((row) => row.on);
  const next = on.filter((row) => row.next).sort((a, b) => a.next.localeCompare(b.next))[0];

  return (
    <SettingsPage page={settingsPage('scheduled')} testId="scheduled-page">
      <ErrorLine message={hostError ?? backupsError} />
      <StatsGroup title="At a glance" testId="scheduled-stats">
        <StatTiles columns={2} label="Timers at a glance">
          <StatTile line="repeat" label="On a timer" value={`${on.length} of ${rows.length}`} hint={rows.length - on.length > 0 ? `${rows.length - on.length} off` : 'All on'} testId="stat-timers" />
          <StatTile line="timer" label="Next run" value={next ? formatDateTime(next.next) : 'None'} hint={next?.name} testId="stat-next" />
        </StatTiles>
      </StatsGroup>
      {GROUPS.map((group) => {
        const list = rows.filter((row) => row.group === group);
        if (list.length === 0) return null;
        return (
          <Group key={group} title={group} label={`${group} schedules`}>
            {list.map((row) => (
              <Row
                key={row.id}
                line={LINES[group]}
                label={row.name}
                hint={row.next && row.on ? `${row.when} · next ${formatDateTime(row.next)}` : row.when}
                value={row.on ? undefined : 'Off'}
                href={row.href}
                name={`Change: ${row.name}`}
                testId={`scheduled-${row.id}`}
              />
            ))}
          </Group>
        );
      })}
    </SettingsPage>
  );
}
