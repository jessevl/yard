/**
 * @file ShortcutsDialog.tsx
 * @description The keyboard shortcuts sheet, opened with `?`: Frameer's `ShortcutSheet` with three clay keycaps in its `header` slot over the list of every shortcut, in words. The table is the sheet; the keycaps are decoration.
 * Used by: AppShell.
 */
import { ShortcutSheet } from '@frameer/components/ui/ShortcutSheet';
import { shortcutSheetRows } from '@/lib/shortcuts';
import { KeysPicture } from '@/pictures/moments';

export function ShortcutsDialog({ onClose }: { onClose: () => void }) {
  return (
    <ShortcutSheet
      rows={shortcutSheetRows()}
      onClose={onClose}
      header={<KeysPicture className="mx-auto mb-3 h-[96px] w-[180px]" />}
      note="Shortcuts do nothing while you are typing in a field or the terminal."
    />
  );
}
