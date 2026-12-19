/**
 * @file settingsPages.ts
 * @description Yard's settings as Frameer's settings kit's data. The Host pane lists its pages in three groups a person recognises by what they hold: **Server** (Updates, Time and language, Power, Services, Hardware), **Yard** (Notifications, Compass, Appearance, About, Set up Yard) and **Tools** (Logs, Scheduled tasks, Terminal). Each page has its kit definition (label, the one line under its title, its neutral icon), and so do the settings pages of other sections that are built from the kit (People's Sign-in and security and Sessions, Your account), so every settings page opens the same way. The search box of the Host pane finds a setting by the words on its row and the extra words here.
 * Rules: the order here is the order of the pane; a page's address never changes (it is in people's bookmarks and in Scheduled tasks' links). Light on purpose: the pane reads it while the pages are their own chunks. A label in HOST_SETTING_ENTRIES is a row's label on its page.
 * Used by: SectionPane (the Host pane and the phone's list), the settings pages (their frame), routing.test.
 */
import type { SettingEntry, SettingsGroupDef, SettingsPageDef } from '@frameer/settings';
import { PAGES, type PageId } from './sections';

/** The pages of the Host pane. */
export type HostPageId = 'host' | 'time' | 'power' | 'services' | 'hardware' | 'notifications' | 'compass' | 'appearance' | 'about' | 'setup' | 'hostlogs' | 'scheduled' | 'terminal';

/** A settings page outside Host, built from the kit. */
export type OtherSettingsPageId = 'security' | 'sessions' | 'account';

const LINES: Record<HostPageId | OtherSettingsPageId, string> = {
  host: 'The server’s packages, Docker and Yard itself.',
  time: 'The server’s name, clock and language.',
  power: 'Restart or shut down, now or on a schedule.',
  services: 'The services Yard relies on.',
  hardware: 'Processor, memory, disks, graphics and sensors.',
  notifications: 'Where Yard sends alerts when something needs you.',
  compass: 'The local AI companion for the apps. Nothing leaves this server.',
  appearance: 'How Yard looks on this device.',
  about: 'This copy of Yard and the server it runs.',
  setup: 'The first-run guide, to go through again.',
  hostlogs: 'The server’s journal.',
  scheduled: 'Everything Yard does on a timer, in the server’s time zone.',
  terminal: 'A shell on the server.',
  security: 'How people sign in to Yard.',
  sessions: 'Where you are signed in to Yard.',
  account: 'Your name, password, two-step sign-in, apps and shares.',
};

/** A page's kit definition, from the section model's label and icon and the line above. */
export function settingsPage<Id extends HostPageId | OtherSettingsPageId>(id: Id): SettingsPageDef<Id> {
  const page = PAGES[id as PageId];
  return { id, label: page.paneLabel ?? page.label, description: LINES[id], line: page.line };
}

export const HOST_GROUPS: ReadonlyArray<SettingsGroupDef<HostPageId>> = [
  { title: 'Server', sections: (['host', 'time', 'power', 'services', 'hardware'] as const).map(settingsPage) },
  { title: 'Yard', sections: (['notifications', 'compass', 'appearance', 'about', 'setup'] as const).map(settingsPage) },
  { title: 'Tools', sections: (['hostlogs', 'scheduled', 'terminal'] as const).map(settingsPage) },
];

/** The Host pane's pages in pane order (the section model lists them in this order too). */
export const HOST_PAGE_ORDER: readonly HostPageId[] = HOST_GROUPS.flatMap((group) => group.sections.map((page) => page.id));

export const HOST_LABELS = Object.fromEntries(HOST_GROUPS.flatMap((group) => group.sections.map((page) => [page.id, page.label]))) as Record<HostPageId, string>;

export function hostHref(id: HostPageId): string {
  return PAGES[id].to;
}

const e = (section: HostPageId, label: string, keywords = ''): SettingEntry<HostPageId> => ({ section, label, keywords });

/** Every setting the Host pane's search finds: its page, its row's label, and words that should find it. */
export const HOST_SETTING_ENTRIES: ReadonlyArray<SettingEntry<HostPageId>> = [
  e('host', 'Install security updates automatically', 'unattended apt automatic upgrades'),
  e('host', 'Check now', 'apt packages refresh look for updates'),
  e('host', 'Docker engine', 'docker update containerd'),
  e('host', 'Yard', 'self update version new release'),
  e('host', 'Install plan', 'when restart window updates schedule'),
  e('time', 'Host name', 'hostname local mdns network name'),
  e('time', 'Display name', 'pretty name server name'),
  e('time', 'Time zone', 'timezone clock zone'),
  e('time', 'Set the clock from the internet', 'ntp network time sync clock'),
  e('time', 'Language', 'locale language'),
  e('power', 'Restart the server on a schedule', 'scheduled reboot weekly nightly'),
  e('power', 'Restart the server', 'reboot'),
  e('power', 'Shut down', 'power off halt'),
  e('services', 'Services', 'systemd docker ssh samba restart unit'),
  e('hardware', 'Hardware', 'cpu processor memory ram gpu graphics sensors temperature'),
  e('notifications', 'Send alerts by e-mail', 'email mail smtp recipients'),
  e('notifications', 'Mail server', 'smtp gmail outlook fastmail icloud provider password sender'),
  e('notifications', 'Recipients', 'email addresses who'),
  e('notifications', 'Send alerts to ntfy', 'ntfy push phone topic token'),
  e('notifications', 'Send alerts to a webhook', 'webhook url signing secret json'),
  e('notifications', 'Quiet time', 'quiet hours night do not disturb'),
  e('notifications', 'Notify when an alert resolves', 'resolved cleared'),
  e('notifications', 'Send a test', 'test notification'),
  e('compass', 'Compass', 'ai local models summaries search voice faces'),
  e('compass', 'Apps', 'ai drift harbour lighthouse reel connect'),
  e('compass', 'Remove Compass', 'delete models uninstall'),
  e('appearance', 'Theme', 'dark light system appearance colour'),
  e('about', 'Version', 'about licence source release'),
  e('about', 'This server', 'statistics apps space disks backups people updates'),
  e('setup', 'Set up Yard', 'first run wizard guide'),
  e('hostlogs', 'Logs', 'journal journalctl log'),
  e('scheduled', 'Scheduled tasks', 'timer cron schedule backups updates restart'),
  e('terminal', 'Terminal', 'shell ssh console command line'),
];
