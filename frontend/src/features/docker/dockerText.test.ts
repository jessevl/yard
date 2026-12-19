/**
 * @file dockerText.test.ts
 * @description Tests of the Docker pages' row lookup, filters, search and backup coverage helpers.
 */
import { describe, expect, it } from 'vitest';
import type { Coverage, DockerContainerRow, DockerImageRow, DockerNetworkRow, DockerVolumeRow } from '@/api';
import { filterContainers, filterImages, filterNetworks, filterVolumes, findContainer, findImage, findNetwork, imageName, plural, portsText, volumeBackup, volumeName } from './dockerText';

const container = (over: Partial<DockerContainerRow>): DockerContainerRow => ({ id: 'a'.repeat(64), name: 'web-1', image: 'nginx:1', state: 'running', status: 'Up', health: '', created: '', ports: [], managed: false, system: false, removable: false, ...over });
const image = (over: Partial<DockerImageRow>): DockerImageRow => ({ id: 'sha256:' + 'b'.repeat(64), tags: ['nginx:1'], size: 1, created: '', containers: 0, apps: [], inUse: false, dangling: false, rollbackFor: [], removable: true, ...over });
const volume = (over: Partial<DockerVolumeRow>): DockerVolumeRow => ({ name: 'data', driver: 'local', mountpoint: '', created: '', size: 1, containers: [], apps: [], inUse: false, anonymous: false, removable: true, ...over });
const network = (over: Partial<DockerNetworkRow>): DockerNetworkRow => ({ id: 'c'.repeat(64), name: 'net', driver: 'bridge', scope: 'local', subnet: '172.19.0.0/16', gateway: '', internal: false, builtin: false, containers: [], apps: [], inUse: false, removable: true, ...over });

describe('finding the row an ?open= value names', () => {
  it('finds containers by id, short id and name', () => {
    const rows = [container({}), container({ id: 'd'.repeat(64), name: 'db-1' })];
    expect(findContainer(rows, 'a'.repeat(64))?.name).toBe('web-1');
    expect(findContainer(rows, 'd'.repeat(12))?.name).toBe('db-1');
    expect(findContainer(rows, 'db-1')?.name).toBe('db-1');
    expect(findContainer(rows, 'dd')).toBeUndefined();
    expect(findContainer(rows, null)).toBeUndefined();
  });
  it('finds images with or without the sha256 prefix, and by tag', () => {
    const rows = [image({})];
    expect(findImage(rows, 'sha256:' + 'b'.repeat(64))).toBeDefined();
    expect(findImage(rows, 'b'.repeat(12))).toBeDefined();
    expect(findImage(rows, 'nginx:1')).toBeDefined();
    expect(findImage(rows, 'nginx:2')).toBeUndefined();
  });
  it('finds networks by id or name', () => {
    const rows = [network({})];
    expect(findNetwork(rows, 'net')).toBeDefined();
    expect(findNetwork(rows, 'c'.repeat(12))).toBeDefined();
  });
});

describe('filters and search', () => {
  it('splits containers into running and stopped, and searches name, image and app', () => {
    const rows = [container({}), container({ id: 'e'.repeat(64), name: 'old', state: 'exited', app: 'immich' })];
    expect(filterContainers(rows, 'running', '').map((c) => c.name)).toEqual(['web-1']);
    expect(filterContainers(rows, 'stopped', '').map((c) => c.name)).toEqual(['old']);
    expect(filterContainers(rows, 'all', 'IMMICH').map((c) => c.name)).toEqual(['old']);
  });
  it('filters images by use and dangling', () => {
    const rows = [image({ inUse: true }), image({ id: 'sha256:x', tags: [], dangling: true }), image({ id: 'sha256:y', tags: ['old:1'] })];
    expect(filterImages(rows, 'inUse', '')).toHaveLength(1);
    expect(filterImages(rows, 'unused', '')).toHaveLength(2);
    expect(filterImages(rows, 'dangling', '')).toHaveLength(1);
    expect(filterImages(rows, 'all', 'old')).toHaveLength(1);
  });
  it('leaves built-in networks out of "unused"', () => {
    const rows = [network({}), network({ name: 'bridge', builtin: true })];
    expect(filterNetworks(rows, 'unused', '').map((n) => n.name)).toEqual(['net']);
  });
  it('filters volumes by use', () => {
    expect(filterVolumes([volume({ inUse: true }), volume({ name: 'idle' })], 'unused', '').map((v) => v.name)).toEqual(['idle']);
  });
});

describe('volume backup coverage', () => {
  const coverage: Coverage = {
    uncovered: 1,
    items: [
      { kind: 'app', ref: 'immich', name: 'Immich', jobs: ['j1'], covered: true, ignored: false },
      { kind: 'app', ref: 'jellyfin', name: 'Jellyfin', jobs: [], covered: false, ignored: false },
    ],
  };
  it('reads coverage by app', () => {
    expect(volumeBackup(['immich'], coverage)).toBe('covered');
    expect(volumeBackup(['immich', 'jellyfin'], coverage)).toBe('partly');
    expect(volumeBackup(['jellyfin'], coverage)).toBe('none');
    expect(volumeBackup([], coverage)).toBe('unowned');
    expect(volumeBackup(['immich'], null)).toBe('none');
  });
});

describe('short texts', () => {
  it('names things', () => {
    expect(imageName(image({ tags: [] }))).toBe('<untagged> ' + 'b'.repeat(12));
    expect(volumeName(volume({ name: 'f'.repeat(64), anonymous: true }))).toBe('f'.repeat(12) + '… (anonymous)');
    expect(portsText([{ private: 80, public: 8080, proto: 'tcp' }, { private: 80, public: 8080, proto: 'tcp' }, { private: 53, proto: 'udp' }])).toBe('8080→80');
    expect(portsText([])).toBe('internal');
    expect(plural(1, 'container')).toBe('1 container');
    expect(plural(3, 'container')).toBe('3 containers');
  });
});
