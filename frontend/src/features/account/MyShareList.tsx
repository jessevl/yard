/**
 * @file MyShareList.tsx
 * @description The shares a person opens, as a group of Frameer's settings kit: each share a row with its access and the address to type in File Explorer or Finder, and under the group the user name and password to use (the hidden share account). A share account whose password isn't set yet says so in words.
 * Used by: AccountPage.
 */
import { Group, Note, Row } from '@frameer/settings';
import type { MyShares } from '@/api';

export function MyShareList({ data }: { data: MyShares | null }) {
  if (!data) {
    return (
      <Group title="Your shares">
        <div className="px-3.5 py-3">
          <Note role="status">Reading your shares…</Note>
        </div>
      </Group>
    );
  }
  const foot = (
    <>
      When asked to sign in, use the user name <b className="font-mono font-semibold text-[var(--ink)]">{data.username}</b> and your Yard password.
      {data.samba === 'pending' ? ' It starts working after your next sign-in to Yard.' : null}
      {data.samba === 'off' ? ' File sharing isn’t set up on this server yet.' : null}
    </>
  );
  return (
    <Group title="Your shares" foot={data.shares.length > 0 ? foot : undefined} testId="my-shares">
      {data.shares.length === 0 ? <Row line="shared" label="No shares yet" hint="An admin can give you one." /> : null}
      {data.shares.map((share) => (
        <Row
          key={share.name}
          line="folder"
          label={share.name}
          value={share.level === 'write' ? 'Read and write' : 'Read only'}
          hint={
            <span className="flex flex-col whitespace-normal">
              <span>
                Windows: <code className="break-all font-mono text-[12px] text-[var(--ink)]">{share.windows}</code>
              </span>
              <span>
                Mac: <code className="break-all font-mono text-[12px] text-[var(--ink)]">{share.mac}</code>
              </span>
            </span>
          }
        />
      ))}
    </Group>
  );
}
