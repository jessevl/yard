/**
 * @file fileKind.ts
 * @description What kind of thing a file in a restore point is, from its extension, so the list draws a picture, a document, a film, a song, an archive, a folder or a plain file with the icon that fits. Pure, so it is tested.
 * Used by: RestorePanel.
 */
export type FileKind = 'folder' | 'image' | 'document' | 'video' | 'audio' | 'archive' | 'file';

const KINDS: Record<Exclude<FileKind, 'folder' | 'file'>, readonly string[]> = {
  image: ['jpg', 'jpeg', 'png', 'gif', 'webp', 'heic', 'heif', 'avif', 'bmp', 'tif', 'tiff', 'svg', 'raw', 'cr2', 'nef', 'dng'],
  document: ['pdf', 'doc', 'docx', 'odt', 'rtf', 'txt', 'md', 'xls', 'xlsx', 'ods', 'csv', 'ppt', 'pptx', 'odp', 'pages', 'numbers', 'key', 'epub'],
  video: ['mp4', 'mkv', 'mov', 'avi', 'webm', 'm4v', 'wmv', 'mpg', 'mpeg'],
  audio: ['mp3', 'flac', 'wav', 'm4a', 'aac', 'ogg', 'opus', 'wma', 'aiff'],
  archive: ['zip', 'tar', 'gz', 'tgz', 'bz2', 'xz', '7z', 'rar', 'zst', 'iso'],
};

export function fileKind(name: string, type: string): FileKind {
  if (type === 'dir') return 'folder';
  const dot = name.lastIndexOf('.');
  const ext = dot > 0 ? name.slice(dot + 1).toLowerCase() : '';
  for (const [kind, list] of Object.entries(KINDS)) if (list.includes(ext)) return kind as FileKind;
  return 'file';
}
