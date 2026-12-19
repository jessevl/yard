/**
 * @file AppAccess.tsx
 * @description A person's apps in the side panel (the phone's version of the Access matrix): one row per installed suite app with Admin, Member or No access, and two presets, "Admin everywhere" and "Member everywhere". Choosing saves at once, like the matrix.
 * Used by: PersonPanel.
 */
import { useEffect } from 'react';
import type { AppChoice, Person } from '@/api';
import { Clock, Lock } from '@/icons/chrome';
import { useAccessStore } from '@/stores/accessStore';
import { AppIcon, OUTLINE_BUTTON, Segmented } from '@/ui/controls';
import { PanelNote, PanelSection } from '@/ui/Property';

const CHOICES: { value: AppChoice; label: string }[] = [
  { value: 'admin', label: 'Admin' },
  { value: 'member', label: 'Member' },
  { value: 'none', label: 'No access' },
];

export function AppAccess({ person }: { person: Person }) {
  const { apps, people, loaded, load, change } = useAccessStore();
  useEffect(() => {
    if (!useAccessStore.getState().loaded) void load();
  }, [load]);
  const row = people[person.id];
  if (!loaded || apps.length === 0 || !row) return null;

  const everywhere = (choice: AppChoice) => void change(person.id, Object.fromEntries(apps.filter((a) => !a.unsupported).map((a) => [a.id, choice])), person.name);

  return (
    <PanelSection title="Apps">
      <PanelNote>
        {person.owner ? `${person.name} set up this server and has every app.` : `Which apps ${person.name} can open, and what they can do there. Saved as you choose.`}
      </PanelNote>
      {apps.map((app) => {
        const cell = row.apps[app.id];
        const role = cell?.role ?? '';
        return (
          <div key={app.id} className="flex flex-col gap-1.5 rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] px-3 py-2">
            <div className="flex items-center gap-2.5">
              <AppIcon initials={app.name} hue="coral" size="sm" app={{ slug: app.id }} />
              <span className="min-w-0 flex-1 truncate text-[13.5px] font-[550] text-[var(--ink)]">{app.name}</span>
              {cell?.state === 'pending' ? (
                <span className="inline-flex items-center gap-1 text-[12px] text-[var(--ink-2)]">
                  <Clock className="h-3.5 w-3.5" aria-hidden="true" />
                  Not sent yet
                </span>
              ) : null}
            </div>
            {person.owner || role === 'owner' ? (
              <span className="inline-flex items-center gap-1.5 text-[13px] text-[var(--ink-2)]">
                <Lock className="h-3.5 w-3.5" aria-hidden="true" />
                Owner
              </span>
            ) : app.unsupported ? (
              <span className="text-[12.5px] text-[var(--hue-orange-ink)]">Update {app.name} to manage its people from Yard</span>
            ) : (
              <>
                <Segmented fillOnPhone options={CHOICES} value={role === 'admin' || role === 'member' ? role : 'none'} label={`${app.name} for ${person.name}`} onChange={(choice) => void change(person.id, { [app.id]: choice }, person.name)} />
                <span className="text-[12px] text-[var(--ink-2)]">{role === 'admin' ? app.roles.admin : role === 'member' ? app.roles.member : null}</span>
              </>
            )}
          </div>
        );
      })}
      {person.owner ? null : (
        <div className="flex flex-wrap gap-2">
          <button type="button" className={OUTLINE_BUTTON} onClick={() => everywhere('admin')}>
            Admin everywhere
          </button>
          <button type="button" className={OUTLINE_BUTTON} onClick={() => everywhere('member')}>
            Member everywhere
          </button>
        </div>
      )}
    </PanelSection>
  );
}
