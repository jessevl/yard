/**
 * @file SettingsPage.tsx
 * @description One settings page on the stage, from Frameer's settings kit: the kit's page frame (the page's neutral 44 px icon tile, its title and one line; on a phone the shell's large title names it and the line stays), the page's parts under it with the kit's spacing, and the blocker that asks before typed text not saved yet is left behind.
 * Used by: the Host pages, Sign-in and security, Sessions and Your account.
 */
import type { ReactNode } from 'react';
import { SettingsPageFrame, type SettingsPageDef } from '@frameer/settings';
import { UnsavedTextGuard } from './UnsavedTextGuard';

export function SettingsPage({ page, wide = false, testId, children }: { page: SettingsPageDef; wide?: boolean; testId?: string; children: ReactNode }) {
  return (
    <div data-testid={testId}>
      <SettingsPageFrame title={page.label} description={page.description} line={page.line} wide={wide}>
        <div className="space-y-6">{children}</div>
      </SettingsPageFrame>
      <UnsavedTextGuard />
    </div>
  );
}
