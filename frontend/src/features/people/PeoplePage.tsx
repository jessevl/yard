/**
 * @file PeoplePage.tsx
 * @description People: one Yard account each, with an e-mail; the same password opens their shares, and an admin can also have a Linux login. A mailbox for each person at the head has its flag up when their folder has new files today. One card per person with their role, shares, authenticator, SSH and last visit; the card opens the person in the side panel. Changes made outside Yard are flagged on the card with the action that fixes them, Linux users Yard doesn't know can be adopted, and the system's own accounts are counted but never listed.
 * Used by: the /people route.
 */
import { useEffect, useState } from 'react';
import { Check } from '@/icons/chrome';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { Segmented } from '@frameer/components/ui/Segmented';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { EmptyScene } from '@/pictures/empty';
import { PanelContent } from '@frameer/shell/StageParts';
import { useAccessStore } from '@/stores/accessStore';
import { usePeopleStore } from '@/stores/peopleStore';
import { useSharesStore } from '@/stores/sharesStore';
import { useUIStore } from '@/stores/uiStore';
import { Banner, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { useSettled } from '@/ui/useSettled';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';
import { AccessMatrix } from './AccessMatrix';
import { AddPersonPanel } from './AddPersonPanel';
import { PersonPanel } from './PersonPanel';
import { RoleCard } from './RoleCard';
import { PersonCard } from './PersonCard';

export function PeoplePage() {
  const { people, found, systemHidden, loaded, error, panel, notice, load, open, dismissNotice } = usePeopleStore();
  const settled = useSettled(loaded || Boolean(error));
  const setPanelOpen = useUIStore((s) => s.setSidePanelOpen);

  const [view, setView] = useState<'list' | 'access'>('list');

  useEffect(() => {
    void load();
  }, [load]);
  // Who has which app follows the people (a person added or removed) and is read again when the view opens.
  useEffect(() => {
    void useAccessStore.getState().load();
    if (view === 'access' && !useSharesStore.getState().loaded) void useSharesStore.getState().load();
  }, [view, people.length]);

  // A change that has not reached its app yet ("Not sent yet") is read again every two seconds until the push lands.
  const waiting = useAccessStore((s) => Object.values(s.people).some((p) => Object.values(p.apps).some((c) => c.state === 'pending')));
  useEffect(() => {
    if (!waiting) return;
    const timer = setInterval(() => void useAccessStore.getState().load(), 2000);
    return () => clearInterval(timer);
  }, [waiting]);

  const show = (next: Parameters<typeof open>[0]) => {
    open(next);
    setPanelOpen(true);
  };
  const selected = panel.kind === 'person' ? people.find((p) => p.id === panel.id) : undefined;

  return (
    <Page testId="people-page">
      <PageHeader
        title="People"
        sub="One account each, with an e-mail. Everyone signs in to Yard; admins manage it, members see their own account, apps and shares."
        actions={
          <>
            <Segmented
              label="View"
              value={view}
              onChange={setView}
              options={[
                { id: 'list', label: 'List' },
                { id: 'access', label: 'Access' },
              ]}
            />
            <button type="button" className={CORAL_BUTTON} onClick={() => show({ kind: 'add' })}>
              Add person
            </button>
          </>
        }
      />
      <ErrorLine message={error} />
      {notice ? (
        <Banner label="Removed" icon={<Check className="h-4 w-4" aria-hidden="true" />} title={notice[0]} action={<button type="button" className={OUTLINE_BUTTON} onClick={dismissNotice}>Dismiss</button>}>
          {notice.slice(1).join(' ')}
        </Banner>
      ) : null}

      {!settled ? <PageSkeleton rows={[[270, 270], [153, 153], 19, 131, 85]} label="Reading the people…" /> : loaded && people.length === 0 ? (
        <p className="text-[13px] text-[var(--ink-2)]">No one yet.</p>
      ) : view === 'access' ? (
        <AccessMatrix people={people} onOpen={(id) => show({ kind: 'person', id })} />
      ) : (
        <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,400px),1fr))]">
          {[...people].sort((a, b) => Number(b.you) - Number(a.you)).map((person) => (
            <PersonCard key={person.id} person={person} selected={selected?.id === person.id} onOpen={() => show({ kind: 'person', id: person.id })} />
          ))}
        </div>
      )}
      {loaded && people.length === 1 ? (
        <EmptyScene scene="people">
          <EmptyState
            kind="shared"
            size="panel"
            title="Only you so far"
            action={
              <button type="button" className={CORAL_BUTTON} onClick={() => show({ kind: 'add' })}>
                Add a person
              </button>
            }
          >
            Add the people who use this box; each gets their own folder.
          </EmptyState>
        </EmptyScene>
      ) : null}
      {settled ? <p className="text-[12.5px] text-[var(--ink-2)]">
        The system’s own accounts{systemHidden ? ` (${systemHidden})` : ''} are hidden. Yard never changes accounts it didn’t create unless you adopt them.
      </p> : null}

      {settled && found.length > 0 ? (
        <section aria-label="Found on this box" className="flex flex-col divide-y divide-[var(--line)] rounded-[20px] border border-[var(--line)] bg-[var(--paper)]">
          {found.map((user) => (
            <div key={user.linuxName} className="flex flex-wrap items-center gap-3 px-4 py-3">
              <span aria-hidden="true" className="grid h-10 w-10 flex-shrink-0 place-items-center rounded-full bg-[var(--paper-3)] text-[14px] font-[650] text-[var(--ink-2)]">
                ?
              </span>
              <span className="min-w-0 flex-[1_1_220px]">
                <span className="block truncate text-[14px] font-[650] text-[var(--ink)]">{user.name}</span>
                <span className="block truncate font-mono text-[11.5px] text-[var(--ink-2)]">
                  {user.linuxName} · {user.canLogIn ? 'can sign in to the server' : 'cannot sign in to the server'}
                </span>
              </span>
              <StatusWord tone="quiet">On the server, not made by Yard</StatusWord>
              <button type="button" aria-label={`Adopt ${user.name}`} className={OUTLINE_BUTTON} onClick={() => show({ kind: 'adopt', user })}>
                Adopt…
              </button>
            </div>
          ))}
        </section>
      ) : null}

      {settled ? <RoleCard /> : null}

      {panel.kind === 'person' && selected ? (
        <PanelContent title={selected.name}>
          <PersonPanel key={selected.id} person={selected} />
        </PanelContent>
      ) : null}
      {panel.kind === 'add' ? (
        <PanelContent title="Add a person">
          <AddPersonPanel key="add" />
        </PanelContent>
      ) : null}
      {panel.kind === 'adopt' ? (
        <PanelContent title={`Adopt ${panel.user.name}`}>
          <AddPersonPanel key={panel.user.linuxName} adopting={panel.user} />
        </PanelContent>
      ) : null}
    </Page>
  );
}
