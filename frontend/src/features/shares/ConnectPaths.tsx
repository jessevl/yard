/**
 * @file ConnectPaths.tsx
 * @description How to open a share: the path Windows takes in Explorer and the address macOS takes in Finder's Connect to Server, each with a copy button.
 * Used by: ShareEditor.
 */
import type { Share } from '@/api';
import { PanelNote, PanelSection } from '@/ui/Property';
import { CopyRow } from './fields';

export function ConnectPaths({ share }: { share: Share }) {
  return (
    <PanelSection title="Connect">
      <div className="flex flex-col gap-2.5">
        <CopyRow label="Windows" value={share.paths.windows} />
        <CopyRow label="Mac" value={share.paths.mac} />
      </div>
      <PanelNote>Sign in with a person’s Yard name and password. On Windows, paste it into the Explorer address bar. On a Mac, choose Go, then Connect to Server in Finder. Only devices on your home network or tailnet can connect.</PanelNote>
    </PanelSection>
  );
}
