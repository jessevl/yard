import { describe, expect, it } from 'vitest';
import { fileKind } from './fileKind';

describe('fileKind', () => {
  it('picks by type and extension', () => {
    expect(fileKind('Photos', 'dir')).toBe('folder');
    expect(fileKind('Wedding album.pdf', 'file')).toBe('document');
    expect(fileKind('IMG_1.HEIC', 'file')).toBe('image');
    expect(fileKind('a.mkv', 'file')).toBe('video');
    expect(fileKind('a.flac', 'file')).toBe('audio');
    expect(fileKind('a.tar.gz', 'file')).toBe('archive');
    expect(fileKind('notes', 'file')).toBe('file');
    expect(fileKind('.bashrc', 'file')).toBe('file');
  });
});
