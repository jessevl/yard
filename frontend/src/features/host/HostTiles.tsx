/**
 * @file HostTiles.tsx
 * @description The settings kit's parts of Host › Updates: the statistics (updates waiting, how many for security, whether a restart is needed after with the kernel running and the newest one, and when the server last looked), the restart row when one is needed (with Restart…), and the Automatic group (the switch for automatic security updates, when installs happen and whether the server restarts by itself, and the row that opens the install plan).
 * Used by: the Host updates page.
 */
import { Group, Row, StatTile, StatTiles, StatusRow, SwitchRow } from '@frameer/settings';
import type { HostUpdates } from '@/api';
import { formatWhen } from '@/lib/format';
import { otherReasons, scheduleFacts } from './hostUpdatesText';

export function UpdatesTiles({ data }: { data: HostUpdates }) {
  const { counts, restart } = data;
  const newKernel = restart.kernel.newest && restart.kernel.newest !== restart.kernel.running;
  return (
    <StatTiles columns={3} label="Updates at a glance">
      <StatTile line="download" label="Waiting" value={<span data-testid="waiting-count">{counts.total}</span>} hint={counts.total === 0 ? 'Up to date' : `${counts.security} for security · ${counts.regular} regular`} testId="stat-waiting" />
      <StatTile
        line="refresh"
        label="Restart after"
        value={<span data-testid="restart-state">{restart.required ? 'Needed' : 'Not needed'}</span>}
        hint={newKernel ? `${restart.kernel.running} → ${restart.kernel.newest}` : restart.kernel.running ? `Kernel ${restart.kernel.running}` : undefined}
        testId="stat-restart"
      />
      <StatTile line="timer" label="Last check" value={data.checkedAt ? formatWhen(data.checkedAt) : 'Not yet'} hint={data.checkError ? 'It failed' : undefined} testId="stat-checked" />
    </StatTiles>
  );
}

/** The row that offers the restart while one is needed: what needs it, and Restart…. */
export function RestartRow({ restart, busy, onRestart }: { restart: HostUpdates['restart']; busy: boolean; onRestart: () => void }) {
  if (!restart.required) return null;
  const also = otherReasons(restart.reasons);
  const newKernel = restart.kernel.newest && restart.kernel.newest !== restart.kernel.running;
  const why = [newKernel ? 'a new kernel' : '', ...also.slice(0, 3)].filter(Boolean).join(', ');
  return (
    <Group title="Restart">
      <StatusRow line="refresh" label="The server needs a restart" hint={why ? `For ${why}.` : 'The server restarts after the install.'} tone="warn" status="Needed" action="Restart…" actionBusy={busy} onAction={onRestart} testId="row-restart-needed" />
    </Group>
  );
}

export function AutomaticGroup({ data, onChange, onPlan }: { data: HostUpdates; onChange: (unattended: boolean) => void; onPlan: () => void }) {
  const { settings } = data;
  const facts = scheduleFacts(settings);
  return (
    <Group title="Automatic" foot={settings.unattended && !data.unattended.confCurrent ? 'Yard is writing its settings for automatic updates.' : undefined} testId="updates-automatic">
      <SwitchRow line="shield" label="Install security updates automatically" on={settings.unattended} onChange={onChange} testId="row-unattended" />
      <Row line="calendarrange" label="Install plan" hint={facts.when} value={facts.restarts === 'Never on its own' ? 'No restarts' : 'Restarts when needed'} onClick={onPlan} testId="row-install-plan" />
    </Group>
  );
}
