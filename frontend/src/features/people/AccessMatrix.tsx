/**
 * @file AccessMatrix.tsx
 * @description People › Access: one row per person and one column per thing they can have: Yard (admin or member), Files (a count; a popover sets none, read or read and write per share), the Linux login (admins only) one column for every installed suite app (Admin, Member or No access, with the app's own words) and one for every app outside the suite that has a route behind Yard sign-in (Can open or No access; admins always). The owner's cells are fixed. A change shows at once and is saved in the background; the last one can be undone. A person whose change has not reached the app yet shows "Not sent yet".
 * Used by: PeoplePage.
 */
import { useRef, useState, type ReactNode } from 'react';
import type { AccessApp, AccessCell, AppChoice, Person, ShareChoice } from '@/api';
import { Clock, Lock } from '@/icons/chrome';
import { useAccessStore } from '@/stores/accessStore';
import { usePeopleStore } from '@/stores/peopleStore';
import { useSharesStore } from '@/stores/sharesStore';
import { AppIcon, Segmented } from '@/ui/controls';
import { ROLE_LABEL } from './peopleText';
import { AppRoleChoices } from './AppRoleChoices';
import { CellPopover } from './CellPopover';
import { PersonTile } from './PersonTile';

const PILL = 'inline-flex min-h-[34px] items-center gap-1.5 whitespace-nowrap rounded-full border px-3 text-[13.5px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';
const TONE = {
  admin: 'border-transparent bg-[var(--coral-soft)] font-medium text-[var(--coral-ink)] hover:bg-[var(--active)]',
  member: 'border-transparent bg-[var(--paper-3)] text-[var(--ink)] hover:bg-[var(--hover)]',
  none: 'border-dashed border-[var(--line-2)] bg-transparent text-[var(--ink-2)] hover:bg-[var(--hover)]',
  fixed: 'cursor-default border-transparent bg-[var(--coral-soft)] font-medium text-[var(--coral-ink)]',
};

const LINUX_WORD = { none: 'None', shell: 'Shell', sudo: 'Shell and sudo' } as const;

function AppCell({ app, person, cell, owner }: { app: AccessApp; person: Person; cell: AccessCell | undefined; owner: boolean }) {
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const change = useAccessStore((s) => s.change);
  const role = cell?.role ?? '';
  if (owner || role === 'owner') {
    return (
      <span className={`${PILL} ${TONE.fixed}`} title={`${person.name} set up this server and has every app`}>
        <Lock className="h-3.5 w-3.5" aria-hidden="true" />
        Owner
      </span>
    );
  }
  if (app.other && role === 'admin') {
    return (
      <span className={`${PILL} ${TONE.fixed}`} title={`Admins can always open ${app.name}`}>
        <Lock className="h-3.5 w-3.5" aria-hidden="true" />
        Always
      </span>
    );
  }
  const word = app.other ? (role === 'member' ? 'Can open' : 'No access') : role === 'admin' ? 'Admin' : role === 'member' ? 'Member' : 'No access';
  const tone = role === 'admin' ? TONE.admin : role === 'member' ? TONE.member : TONE.none;
  return (
    <span className="inline-flex items-center gap-1.5">
      <button
        ref={button}
        type="button"
        className={`${PILL} ${tone}`}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`${app.name} for ${person.name}: ${word}`}
        disabled={app.unsupported}
        onClick={() => setOpen((v) => !v)}
      >
        {word}
      </button>
      {cell?.state === 'pending' ? (
        <span className="inline-flex items-center gap-1 text-[12px] text-[var(--ink-2)]" title={cell.message && cell.message !== 'Not sent yet' ? cell.message : undefined}>
          <Clock className="h-3.5 w-3.5" aria-hidden="true" />
          Not sent yet
        </span>
      ) : null}
      {open ? (
        <CellPopover anchor={button} label={`${app.name} for ${person.name}`} onClose={() => setOpen(false)}>
          <AppRoleChoices
            app={app}
            person={person.name}
            role={role}
            onPick={(choice: AppChoice) => {
              setOpen(false);
              button.current?.focus();
              void change(person.id, { [app.id]: choice }, person.name);
            }}
          />
        </CellPopover>
      ) : null}
    </span>
  );
}

const FILES_CHOICES: { value: ShareChoice; label: string }[] = [
  { value: 'none', label: 'None' },
  { value: 'read', label: 'Read' },
  { value: 'write', label: 'Read and write' },
];

function FilesCell({ person }: { person: Person }) {
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const shares = useSharesStore((s) => s.shares);
  const update = usePeopleStore((s) => s.update);
  const [error, setError] = useState<string | null>(null);
  const grants: Record<string, ShareChoice> = Object.fromEntries(person.shares.map((share) => [share.id, share.level as ShareChoice]));
  const count = person.shares.length;
  const set = (id: string, level: ShareChoice) => {
    setError(null);
    update(person.id, { shares: { ...grants, [id]: level } })
      .then(() => useSharesStore.getState().load())
      .catch(() => setError('Yard could not change the shares.'));
  };
  return (
    <>
      <button ref={button} type="button" className={`${PILL} ${count > 0 ? TONE.member : TONE.none}`} aria-haspopup="dialog" aria-expanded={open} aria-label={`Files for ${person.name}: ${count === 0 ? 'none' : `${count} ${count === 1 ? 'share' : 'shares'}`}`} onClick={() => setOpen((v) => !v)}>
        {count === 0 ? 'None' : `${count} ${count === 1 ? 'share' : 'shares'}`}
      </button>
      {open ? (
        <CellPopover anchor={button} label={`Files for ${person.name}`} onClose={() => setOpen(false)}>
          <p className="px-2.5 pb-0.5 pt-1.5 text-[12.5px] text-[var(--ink-2)]">Shares {person.name} can open from a computer</p>
          {shares.length === 0 ? <p className="px-2.5 py-2 text-[13px] text-[var(--ink-2)]">There are no shares yet. Make one on the Shares page.</p> : null}
          {shares.map((share) => (
            <div key={share.id} className="flex flex-col gap-1 px-2.5 py-1.5">
              <span className="truncate text-[13.5px] font-medium text-[var(--ink)]">{share.name}</span>
              <Segmented options={FILES_CHOICES} value={grants[share.id] ?? 'none'} label={`Access to ${share.name}`} onChange={(level) => set(share.id, level)} />
            </div>
          ))}
          {error ? <p role="alert" className="px-2.5 py-1 text-[12.5px] text-[var(--hue-red-ink)]">{error}</p> : null}
        </CellPopover>
      ) : null}
    </>
  );
}

function Head({ children, group = false }: { children: ReactNode; group?: boolean }) {
  return <th scope="col" className={`whitespace-nowrap px-2 py-2.5 text-left align-bottom text-[13px] font-medium text-[var(--ink-2)] ${group ? 'border-l border-[var(--line)]' : ''}`}>{children}</th>;
}

export function AccessMatrix({ people, onOpen }: { people: Person[]; onOpen: (id: string) => void }) {
  const apps = useAccessStore((s) => s.apps);
  const rows = useAccessStore((s) => s.people);
  const error = useAccessStore((s) => s.error);
  const undoStep = useAccessStore((s) => s.undoStep);
  const undo = useAccessStore((s) => s.undo);
  const clearError = useAccessStore((s) => s.clearError);
  const anyAdmin = people.some((p) => p.role === 'admin');
  const order = [...people].sort((a, b) => Number(b.you) - Number(a.you));

  return (
    <div className="flex flex-col gap-2" data-testid="access-matrix">
      <div className="flex min-h-8 flex-wrap items-center gap-2 text-[12.5px] text-[var(--ink-2)]" role="status">
        {undoStep ? (
          <>
            <span>Saved for {undoStep.name}.</span>
            <button type="button" className="rounded-full border border-[var(--line-2)] px-3 py-1 text-[13px] font-medium text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" onClick={() => void undo()}>
              Undo
            </button>
          </>
        ) : (
          <span>Click a cell to change it. Each change is saved at once.</span>
        )}
        {error ? (
          <button type="button" role="alert" className="text-left text-[var(--hue-red-ink)] underline" onClick={clearError}>
            {error}
          </button>
        ) : null}
      </div>
      <div className="overflow-x-auto rounded-[20px] border border-[var(--line)] bg-[var(--paper)]">
        <table className="w-full border-collapse text-[13.5px]">
          <caption className="sr-only">Who has what</caption>
          <thead>
            <tr>
              <Head>Person</Head>
              <Head>Yard</Head>
              <Head>Files</Head>
              {anyAdmin ? <Head>Linux login</Head> : null}
              {apps.map((app) => (
                <Head key={app.id} group>
                  <span className="flex flex-col gap-1.5">
                    <AppIcon initials={app.name} hue="coral" size="md" app={{ slug: app.id }} />
                    <span>{app.name}</span>
                    {app.unsupported ? <span className="max-w-[180px] whitespace-normal text-[12px] font-normal text-[var(--hue-orange-ink)]">Update {app.name} to manage its people from Yard</span> : null}
                  </span>
                </Head>
              ))}
            </tr>
          </thead>
          <tbody>
            {order.map((person) => (
              <tr key={person.id} className="border-t border-[var(--line)]">
                <td className="py-2 pl-4 pr-2">
                  <button type="button" onClick={() => onOpen(person.id)} className="flex items-center gap-2.5 rounded-md text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" aria-label={`Open ${person.name}`}>
                    <PersonTile person={person} size={30} />
                    <span className="flex min-w-0 flex-col">
                      <span className="truncate font-[600] text-[var(--ink)]">
                        {person.name}
                        {person.you ? <span className="ml-1.5 text-[12px] font-medium text-[var(--ink-2)]">· you</span> : null}
                      </span>
                      <span className="truncate text-[12px] text-[var(--ink-2)]">{person.email}</span>
                    </span>
                  </button>
                </td>
                <td className="px-2 py-2">
                  <button type="button" onClick={() => onOpen(person.id)} className={`${PILL} ${person.role === 'admin' ? TONE.admin : TONE.member}`} aria-label={`${person.name} is ${person.owner ? 'the owner' : ROLE_LABEL[person.role]} in Yard. Open to change`}>
                    {person.owner ? 'Owner' : ROLE_LABEL[person.role]}
                  </button>
                </td>
                <td className="px-2 py-2">
                  <FilesCell person={person} />
                </td>
                {anyAdmin ? (
                  <td className="px-2 py-2">
                    {person.role === 'admin' ? (
                      <button type="button" onClick={() => onOpen(person.id)} className={`${PILL} ${person.login === 'none' ? TONE.none : TONE.member}`} aria-label={`Linux login of ${person.name}: ${LINUX_WORD[person.login]}. Open to change`}>
                        {LINUX_WORD[person.login]}
                      </button>
                    ) : (
                      <span className="text-[12.5px] text-[var(--ink-2)]">Admins only</span>
                    )}
                  </td>
                ) : null}
                {apps.map((app) => (
                  <td key={app.id} className="border-l border-[var(--line)] px-2 py-2">
                    <AppCell app={app} person={person} cell={rows[person.id]?.apps[app.id]} owner={person.owner} />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="flex flex-wrap gap-x-4 gap-y-1 text-[12.5px] text-[var(--ink-2)]">
        <span>Admin: manages the app’s settings</span>
        <span>Member: uses it with their own data</span>
        <span>{apps.length === 0 ? 'Install an app and it gets a column here.' : 'Only installed apps get a column.'}</span>
      </p>
    </div>
  );
}

