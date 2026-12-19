/**
 * @file sections.ts
 * @description Yard's sections (what the rail lists, in rail order), the pages of a section's pane, which section and page a path belongs to, and what each page says while it is still empty. Overview's pane lists Overview, Alerts, Activity and Resources; Apps lists its views and the Docker pages under a kicker; Host lists its settings pages, grouped as Server, Yard and Tools (settingsPages.ts); the other sections have no pane until they have something to list.
 * Based on drift@62684fe:frontend/src/app/shell/views.ts
 * Used by: the rail, the pane, the phone tab bar, the breadcrumb and the section routes.
 */
import type { LineName } from '@/icons/LineIcon';

export type SectionId = 'overview' | 'apps' | 'storage' | 'backups' | 'network' | 'people' | 'host';

export type PageId = 'overview' | 'alerts' | 'activity' | 'resources' | 'updates' | 'logs' | 'containers' | 'images' | 'volumes' | 'networks' | 'notifications' | 'security' | 'sessions' | 'audit' | 'account' | 'folders' | 'moves' | 'shares' | 'setup' | 'hardware' | 'services' | 'hostlogs' | 'power' | 'time' | 'terminal' | 'restore' | 'history' | 'destinations' | 'addresses' | 'away' | 'internet' | 'connection' | 'scheduled' | 'appearance' | 'about' | 'compass' | Exclude<SectionId, 'overview'>;

export interface PageDef {
  id: PageId;
  label: string;
  to: string;
  line: LineName;
  /** The pane row's name when it differs from the page's (Apps: "All apps"). */
  paneLabel?: string;
  /** A group heading the pane shows above this page (Apps: "Docker"). */
  kicker?: string;
  /** What the empty page says: honest about what Yard does today. */
  empty: { title: string; description: string };
}

export interface SectionDef {
  id: SectionId;
  label: string;
  /** Where the rail entry leads. */
  to: string;
  /** The line icon of the rail and the phone tab bar. */
  line: LineName;
  /** The pages its pane lists; none means the section has no pane. */
  pages: readonly PageId[];
}

export const PAGES: Record<PageId, PageDef> = {
  overview: {
    id: 'overview',
    label: 'Overview',
    to: '/',
    line: 'gauge',
    empty: { title: 'Yard is running', description: 'Host health, apps, disks and backups will show here once Yard reads them. For now this is the empty shell.' },
  },
  alerts: {
    id: 'alerts',
    label: 'Alerts',
    to: '/alerts',
    line: 'bell',
    empty: { title: 'No alerts', description: 'When a disk, a backup, an app or an update needs you, it will show here. Yard does not watch anything yet.' },
  },
  activity: {
    id: 'activity',
    label: 'Activity',
    to: '/activity',
    line: 'activity',
    empty: { title: 'No activity to show yet', description: 'Yard records every sign-in and every change it makes to this server. Open Activity to read it.' },
  },
  resources: {
    id: 'resources',
    label: 'Resources',
    to: '/resources',
    line: 'cpu',
    empty: { title: 'No readings yet', description: 'CPU, memory, disk and network use will show here. Yard does not measure them yet.' },
  },
  apps: {
    id: 'apps',
    label: 'Apps',
    paneLabel: 'All apps',
    to: '/apps',
    line: 'allboards',
    empty: { title: 'No apps yet', description: 'Apps run from Docker Compose files. Add one from a compose file or a single container.' },
  },
  updates: {
    id: 'updates',
    label: 'Updates',
    to: '/updates',
    line: 'download',
    empty: { title: 'Updates are on each app', description: 'Yard checks each app’s images against their registries every day. Apps with a newer image are marked on the Apps page; open an app to update it, choose its policy or go back.' },
  },
  logs: {
    id: 'logs',
    label: 'Logs',
    to: '/logs',
    line: 'list',
    empty: { title: 'No logs to show', description: 'Pick an app to read and follow its log.' },
  },
  containers: {
    id: 'containers',
    label: 'Containers',
    to: '/docker/containers',
    line: 'allboards',
    kicker: 'Docker',
    empty: { title: 'No containers', description: 'Docker has no containers on this server.' },
  },
  images: {
    id: 'images',
    label: 'Images',
    to: '/docker/images',
    line: 'versions',
    empty: { title: 'No images', description: 'Docker has no images on this server.' },
  },
  volumes: {
    id: 'volumes',
    label: 'Docker storage',
    to: '/docker/volumes',
    line: 'archive',
    empty: { title: 'No app data kept by Docker', description: 'Docker keeps no app data of its own on this server.' },
  },
  networks: {
    id: 'networks',
    label: 'Networks',
    to: '/docker/networks',
    line: 'shared',
    empty: { title: 'No networks', description: 'Docker has no networks of its own on this server.' },
  },
  notifications: {
    id: 'notifications',
    label: 'Notifications',
    to: '/host/notifications',
    line: 'bell',
    empty: { title: 'Notifications', description: 'Where Yard sends alerts.' },
  },
  scheduled: {
    id: 'scheduled',
    label: 'Scheduled tasks',
    to: '/host/scheduled',
    line: 'calendarrange',
    empty: { title: 'Scheduled tasks', description: 'Everything Yard runs on a timer.' },
  },
  appearance: {
    id: 'appearance',
    label: 'Appearance',
    to: '/host/appearance',
    line: 'palette',
    empty: { title: 'Appearance', description: 'The theme of this browser.' },
  },
  compass: {
    id: 'compass',
    label: 'Compass',
    to: '/host/compass',
    line: 'sparkle',
    empty: { title: 'Compass', description: 'The local AI companion for the apps.' },
  },
  about: {
    id: 'about',
    label: 'About',
    to: '/host/about',
    line: 'info',
    empty: { title: 'About Yard', description: 'Version, licence and source.' },
  },
  setup: {
    id: 'setup',
    label: 'Set up Yard',
    to: '/host/setup',
    line: 'server',
    empty: { title: 'Set up Yard', description: 'The first-run guide: name, disks, reaching Yard, backups and a first app.' },
  },
  storage: {
    id: 'storage',
    label: 'Storage',
    paneLabel: 'Disks',
    to: '/storage',
    line: 'mydrive',
    empty: { title: 'No disks found', description: 'Yard found no disks it can manage on this server.' },
  },
  folders: {
    id: 'folders',
    label: 'Folders',
    to: '/storage/folders',
    line: 'archive',
    empty: { title: 'No folders yet', description: 'Make a folder on a disk, then point a share or an app at it.' },
  },
  moves: {
    id: 'moves',
    label: 'Moves',
    to: '/storage/moves',
    line: 'move',
    empty: { title: 'No moves yet', description: 'A move copies files from one disk to another while everything keeps running. Start one from a folder or an app’s files on the Disks page.' },
  },
  shares: {
    id: 'shares',
    label: 'Shares',
    to: '/storage/shares',
    line: 'shared',
    empty: { title: 'No shares yet', description: 'A share opens one of your folders from Windows, Mac and Linux computers on your network.' },
  },
  backups: {
    id: 'backups',
    label: 'Backups',
    to: '/backups',
    line: 'archive',
    empty: { title: 'No backups yet', description: 'Backups of app data and of Yard itself will be set up here. Nothing is backed up by Yard yet.' },
  },
  restore: {
    id: 'restore',
    label: 'Restore',
    to: '/backups/restore',
    line: 'versions',
    empty: { title: 'Nothing to restore yet', description: 'Restore an app, a folder or Yard’s settings from a backup or straight from a destination.' },
  },
  history: {
    id: 'history',
    label: 'History',
    to: '/backups/history',
    line: 'activity',
    empty: { title: 'No backup runs yet', description: 'Every run of every backup is listed here, with how it ended.' },
  },
  destinations: {
    id: 'destinations',
    label: 'Destinations',
    to: '/backups/destinations',
    line: 'archive',
    empty: { title: 'No destinations yet', description: 'A destination is where backups are kept: a USB disk, a folder, S3-compatible storage, an SFTP server or Azure Blob Storage.' },
  },
  network: {
    id: 'network',
    label: 'Network',
    to: '/network',
    line: 'elbow',
    paneLabel: 'Routes',
    empty: { title: 'Network is not here yet', description: 'Local names, HTTPS, Tailscale and public access are set up here.' },
  },
  addresses: {
    id: 'addresses',
    label: 'Addresses',
    to: '/network/addresses',
    line: 'tag',
    empty: { title: 'Addresses', description: 'What you type to open Yard and your apps.' },
  },
  away: {
    id: 'away',
    label: 'Away from home',
    to: '/network/away',
    line: 'send',
    empty: { title: 'Away from home', description: 'Your apps on your phone and laptop, anywhere.' },
  },
  internet: {
    id: 'internet',
    label: 'From the internet',
    to: '/network/internet',
    line: 'globe',
    empty: { title: 'From the internet', description: 'For people outside your home and tailnet.' },
  },
  connection: {
    id: 'connection',
    label: 'Connection',
    to: '/network/connection',
    line: 'cpu',
    empty: { title: 'Connection', description: 'How this box is connected, and what listens on it.' },
  },
  people: {
    id: 'people',
    label: 'People',
    to: '/people',
    line: 'people',
    empty: { title: 'Only you, for now', description: 'Add the people who use the shares and sign in to Yard. You are this server’s first admin.' },
  },
  account: {
    id: 'account',
    label: 'Your account',
    to: '/account',
    line: 'people',
    empty: { title: 'Your account', description: 'Your name, e-mail, password, apps and shares.' },
  },
  security: {
    id: 'security',
    label: 'Sign-in and security',
    to: '/people/security',
    line: 'shield',
    empty: { title: 'Sign-in and security', description: 'How people sign in to Yard.' },
  },
  sessions: {
    id: 'sessions',
    label: 'Sessions',
    to: '/people/sessions',
    line: 'monitor',
    empty: { title: 'No sessions', description: 'Where you are signed in to Yard.' },
  },
  audit: {
    id: 'audit',
    label: 'Audit log',
    to: '/people/audit',
    line: 'log',
    empty: { title: 'Nothing in the audit log yet', description: 'Every change Yard makes is written here.' },
  },
  hardware: {
    id: 'hardware',
    label: 'Hardware',
    to: '/host/hardware',
    line: 'cpu',
    empty: { title: 'Hardware', description: 'The processor, memory, disks, graphics cards and sensors of this server.' },
  },
  services: {
    id: 'services',
    label: 'Services',
    to: '/host/services',
    line: 'list',
    empty: { title: 'Services', description: 'The services Yard relies on.' },
  },
  hostlogs: {
    id: 'hostlogs',
    label: 'Logs',
    to: '/host/logs',
    line: 'log',
    empty: { title: 'Server logs', description: 'The server’s journal.' },
  },
  power: {
    id: 'power',
    label: 'Power',
    to: '/host/power',
    line: 'power',
    empty: { title: 'Power', description: 'Restart or shut down the server.' },
  },
  time: {
    id: 'time',
    label: 'Time and language',
    to: '/host/time',
    line: 'globe',
    empty: { title: 'Time and language', description: 'The server’s name, time zone, network time and language.' },
  },
  terminal: {
    id: 'terminal',
    label: 'Terminal',
    to: '/host/terminal',
    line: 'terminal',
    empty: { title: 'Terminal', description: 'A shell on the server.' },
  },
  host: {
    id: 'host',
    label: 'Host',
    to: '/host',
    line: 'upload',
    paneLabel: 'Updates',
    empty: { title: 'Updates', description: 'Updates of the server, Docker and Yard itself, restarts and the server’s own settings are handled here.' },
  },
};

/** The rail's order. */
export const SECTIONS: readonly SectionDef[] = [
  { id: 'overview', label: 'Overview', to: '/', line: 'gauge', pages: ['overview', 'alerts', 'activity', 'resources'] },
  { id: 'apps', label: 'Apps', to: '/apps', line: 'allboards', pages: ['apps', 'updates', 'logs', 'containers', 'images', 'volumes', 'networks'] },
  { id: 'storage', label: 'Storage', to: '/storage', line: 'mydrive', pages: ['storage', 'folders', 'shares', 'moves'] },
  { id: 'backups', label: 'Backups', to: '/backups', line: 'archive', pages: ['backups', 'restore', 'history', 'destinations'] },
  { id: 'network', label: 'Network', to: '/network/addresses', line: 'globe', pages: ['addresses', 'network', 'away', 'internet', 'connection'] },
  { id: 'people', label: 'People', to: '/people', line: 'people', pages: ['people', 'account', 'security', 'sessions', 'audit'] },
  { id: 'host', label: 'Host', to: '/host', line: 'server', pages: ['host', 'time', 'power', 'services', 'hardware', 'notifications', 'compass', 'appearance', 'about', 'setup', 'hostlogs', 'scheduled', 'terminal'] },
];

export function getSection(id: SectionId): SectionDef {
  return SECTIONS.find((section) => section.id === id) ?? (SECTIONS[0] as SectionDef);
}

/** Whether a path is a page's path or below it, by whole segments (`/apps/immich` is under `/apps`, `/appsx` is not). */
function under(pathname: string, to: string): boolean {
  if (to === '/') return pathname === '/';
  return pathname === to || pathname.startsWith(`${to}/`);
}

/** The page a path shows: the page with the longest path the path is under; `/` and anything unknown is Overview. */
export function pageOfPath(pathname: string): PageId {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname;
  let best: PageDef | null = null;
  for (const page of Object.values(PAGES)) {
    if (under(path, page.to) && (!best || page.to.length > best.to.length)) best = page;
  }
  return best ? best.id : 'overview';
}

/** The section a path belongs to: Overview's pages belong to Overview, every other page is its own section. */
export function sectionOfPath(pathname: string): SectionId {
  const page = pageOfPath(pathname);
  const owner = SECTIONS.find((section) => section.pages.includes(page));
  return owner ? owner.id : (page as SectionId);
}

export interface Crumb {
  label: string;
  href?: string;
}

/** The section, then the page when it is not the section's own landing, then what the page shows below it (an app's name), when it says. */
export function crumbsFor(pathname: string, detail?: string | null): Crumb[] {
  const section = getSection(sectionOfPath(pathname));
  const page = PAGES[pageOfPath(pathname)];
  const crumbs: Crumb[] = page.to === section.to ? [{ label: section.label, href: section.to }] : [{ label: section.label, href: section.to }, { label: page.label, href: page.to }];
  if (detail) return [...crumbs, { label: detail }];
  const last = crumbs[crumbs.length - 1];
  if (last) delete last.href;
  return crumbs;
}
