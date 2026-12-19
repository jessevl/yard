/**
 * @file AboutPage.tsx
 * @description About (Host › Yard), from Frameer's settings kit: this copy of Yard (version, image, its updates and the recovery key), "This server" as statistics tiles (apps, space with its last 30 days, the newest backup with its destination's size over 30 days, people, updates waiting, uptime), and where the source lives. It reads the same status as the Yard row on Updates; it never checks for a new version itself.
 * Used by: the /host/about route.
 */
import { useEffect } from 'react';
import { Group, Note, Row, StatTile, StatTiles, StatsGroup } from '@frameer/settings';
import { formatBytes, formatUptime, formatWhen } from '@/lib/format';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { useServerStats } from './serverStats';

function ServerStats() {
  const { apps, storage, summary, jobs, backup, people, updates, spaceTrend, backupTrend } = useServerStats();
  const admins = people?.filter((p) => p.role === 'admin').length ?? 0;
  const enabledJobs = jobs?.filter((j) => j.enabled).length ?? 0;
  return (
    <StatsGroup title="This server" foot="Space counts the data disks; a backup’s size is what it holds, before deduplication." testId="server-stats">
      <StatTiles columns={3} label="This server at a glance">
        <StatTile line="allboards" label="Apps" value={apps ? `${apps.running} of ${apps.all}` : '…'} hint={apps ? (apps.attention > 0 ? `${apps.attention} need a look` : 'running') : undefined} testId="stat-apps" />
        <StatTile
          line="mydrive"
          label="Space used"
          value={storage ? formatBytes(storage.total.used) : '…'}
          hint={storage ? `of ${formatBytes(storage.total.size)} · ${formatBytes(storage.total.free)} free` : undefined}
          trend={spaceTrend.length > 1 ? { points: spaceTrend, label: 'Space used over 30 days', format: formatBytes } : undefined}
          testId="stat-space"
        />
        <StatTile
          line="archive"
          label="Last backup"
          value={jobs ? (backup ? formatWhen(backup.finishedAt) : 'None yet') : '…'}
          hint={jobs ? (backup ? `${formatBytes(backup.totalBytes)} · ${enabledJobs} ${enabledJobs === 1 ? 'job' : 'jobs'} on` : `${enabledJobs} ${enabledJobs === 1 ? 'job' : 'jobs'} on`) : undefined}
          trend={backupTrend.length > 1 ? { points: backupTrend, label: 'Stored at the destination over 30 days', format: formatBytes } : undefined}
          testId="stat-backup"
        />
        <StatTile line="people" label="People" value={people ? String(people.length) : '…'} hint={people ? `${admins} ${admins === 1 ? 'admin' : 'admins'} · ${people.length - admins} ${people.length - admins === 1 ? 'member' : 'members'}` : undefined} testId="stat-people" />
        <StatTile line="download" label="Updates waiting" value={updates ? String(updates.total) : '…'} hint={updates ? (updates.total === 0 ? 'Up to date' : `${updates.security} for security`) : undefined} testId="stat-updates" />
        <StatTile line="timer" label="Up for" value={summary ? formatUptime(summary.uptime) : '…'} hint={summary?.os} testId="stat-uptime" />
      </StatTiles>
    </StatsGroup>
  );
}

export function AboutPage() {
  const status = useYardUpdateStore((s) => s.status);
  const error = useYardUpdateStore((s) => s.error);
  useEffect(() => {
    void useYardUpdateStore.getState().load();
  }, []);

  return (
    <SettingsPage page={settingsPage('about')} testId="about-page">
      <ErrorLine message={error} />
      <Group title="This copy of Yard">
        <Row line="info" label="Version" value={status ? status.version || 'Unknown' : 'Reading…'} testId="row-version" />
        <Row line="box" label="Image" value={status ? status.image || 'Unknown' : 'Reading…'} testId="row-image" />
        <Row line="upload" label={status?.updateAvailable ? 'Update Yard' : 'Yard updates'} value={status?.updateAvailable ? 'A new version is out' : undefined} href="/host" testId="row-yard-updates" />
        <Row line="key" label="Recovery key" value="In Backups" href="/backups" testId="row-recovery-key" />
      </Group>
      <ServerStats />
      <Group title="Source" foot="Yard manages one Ubuntu or Debian home server from the browser.">
        <Row line="file" label="Licence" value="GNU AGPL 3.0" />
        <Row line="code" label="Source" value="github.com/jessevl/yard" href="https://github.com/jessevl/yard" external />
        <Row line="link" label="Built on" value="Drift and Frameer" href="https://github.com/jessevl/drift" external />
      </Group>
      {!status && !error ? <Note role="status">Reading…</Note> : null}
    </SettingsPage>
  );
}
