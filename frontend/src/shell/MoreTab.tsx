/**
 * @file MoreTab.tsx
 * @description The phone tab bar's last tab: More, which opens a sheet with the other sections (Network, People, Host), the account menu (name, theme, Your account, Sign out) and, with another suite app installed, the suite apps list (the phone's app switcher). It is a `node` tab of Frameer's PhoneTabBar, drawn with the bar's own `fr-tab` styling; it is the current tab while one of its sections is.
 * Based on drift@62684fe:frontend/src/app/shell/MobileTabBar.tsx (Drift's "Spaces" tab is More here).
 * Used by: AppShell.
 */
import { useState } from 'react';
import { MobileSheet } from '@frameer/components';
import { AppLink } from '@frameer/shell/AppLink';
import { SuiteAppsList } from '@frameer/shell/AppSwitcher';
import type { SuiteLink } from '@frameer/shell/suiteApps';
import { LineIcon } from '@/icons/LineIcon';
import { AccountMenuBody } from './AccountMenu';
import { getSection, type SectionId } from './sections';

/** Sections reached through More. */
const MORE_SECTIONS: readonly SectionId[] = ['network', 'people', 'host'];

const ROW = 'icon-hv flex h-[50px] w-full items-center gap-3 rounded-[var(--radius-tree)] px-3 text-left text-[15px] text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] focus-visible:outline-none';

export function MoreTab({ activeSection, suiteApps }: { activeSection: SectionId | null; suiteApps: readonly SuiteLink[] }) {
  const [open, setOpen] = useState(false);
  const active = activeSection !== null && MORE_SECTIONS.includes(activeSection);
  return (
    <>
      <button type="button" className="fr-tab" data-on={active} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(true)}>
        <LineIcon name="more" size={22} inherit />
        <span>More</span>
      </button>
      <MobileSheet isOpen={open} onClose={() => setOpen(false)} title="More">
        <div className="flex flex-col gap-1 px-3 pb-4">
          <nav aria-label="More sections" className="flex flex-col">
            {MORE_SECTIONS.map((id) => {
              const section = getSection(id);
              const current = id === activeSection;
              return (
                <AppLink key={id} href={section.to} aria-current={current ? 'page' : undefined} onClick={() => setOpen(false)} className={`${ROW} ${current ? 'font-semibold' : ''}`}>
                  <LineIcon name={section.line} size={20} />
                  {section.label}
                </AppLink>
              );
            })}
          </nav>
          <div className="border-t border-[var(--line)] pt-3">
            <AccountMenuBody close={() => setOpen(false)} />
          </div>
          <SuiteAppsList current="yard" apps={suiteApps} onNavigate={() => setOpen(false)} />
        </div>
      </MobileSheet>
    </>
  );
}
