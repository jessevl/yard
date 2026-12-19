/**
 * @file destinationKinds.ts
 * @description The line icon of each destination kind (USB disk, folder, S3, SFTP, Azure) and the choice cards of the Add a destination dialog: a title and one line each.
 * Used by: the destination cards, the destinations table and the destination dialog.
 */
import type { DestinationKind } from '@/api';
import { Azure, Cloud, HardDrive, Server, Usb } from '@/icons/chrome';

export const DESTINATION_ICON = { usb: Usb, local: HardDrive, s3: Cloud, sftp: Server, azure: Azure } as const;

export const KIND_CHOICES: readonly { kind: DestinationKind; title: string; line: string }[] = [
  { kind: 'usb', title: 'USB disk', line: 'A USB disk here, copied to whenever it is plugged in.' },
  { kind: 'local', title: 'Disk in this server', line: 'A folder on another disk inside this server.' },
  { kind: 'sftp', title: 'Computer on the network', line: 'Another computer, reached over SFTP.' },
  { kind: 's3', title: 'Object storage', line: 'S3 or a compatible service, off-site.' },
  { kind: 'azure', title: 'Azure Blob Storage', line: 'Microsoft’s cloud storage, off-site.' },
];
