/**
 * @file kindIcons.ts
 * @description The icon for each kind of file (fileKind.ts): one place for the stored-files list and the list of names.
 * Used by: RestorePanel, NamesBrowser.
 */
import { type YardIcon, Archive, FileIcon, FileText, Film, Folder, Music, Photo } from '@/icons/chrome';
import type { FileKind } from './fileKind';

export const KIND_ICON: Record<FileKind, YardIcon> = { folder: Folder, image: Photo, document: FileText, video: Film, audio: Music, archive: Archive, file: FileIcon };
