/**
 * @file index.tsx
 * @description A person's mailbox as a sized picture box, 92 by 110. Decoration: the name and "Admin · new files today" sit under it in the page. The canvas loads lazily, so the clay kit stays out of the entry chunk.
 * Used by: nothing on a page at the moment (the roster is shown once, as cards).
 */
import type { Person } from '@/api';
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import { mailboxModel, type MailboxModel } from './model';

const MailboxCanvas = lazyPicture<{ model: MailboxModel }>(() => import('./MailboxCanvas').then((m) => ({ default: m.MailboxCanvas })));

export function MailboxPicture({ person }: { person: Pick<Person, 'linuxName' | 'role' | 'homeChangedAt'> }) {
  const { linuxName, role, homeChangedAt } = person;
  const model = mailboxModel({ linuxName, role, homeChangedAt });
  return (
    <PictureBox className="h-[110px] w-[92px] flex-shrink-0">
      <MailboxCanvas model={model} />
    </PictureBox>
  );
}
