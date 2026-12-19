/**
 * @file AuditPage.tsx
 * @description The audit log: every change Yard makes and every sign-in, newest first, a page at a time. Filters by person, area and target text; a row opens the entry in the side panel. Passwords and keys are never in it.
 * Used by: the /people/audit route.
 */
import { useEffect, useState } from 'react';
import { formatDateTime } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { PanelContent } from '@frameer/shell/StageParts';
import { useAuditStore } from '@/stores/auditStore';
import { usePeopleStore } from '@/stores/peopleStore';
import { Card } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { SelectField, TextField } from '@/ui/fields';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { AuditPanel } from './AuditPanel';
import { AUDIT_AREAS, detailText, who } from './auditText';

const COLUMNS = 'minmax(0,1.5fr) minmax(0,1fr) 120px 150px';

export function AuditPage() {
  const { items, next, loaded, loadingMore, error, filter, load, loadMore, setFilter } = useAuditStore();
  const people = usePeopleStore((s) => s.people);
  const { id, select } = useSelectedRow();
  const [target, setTarget] = useState(filter.target ?? '');
  useEffect(() => {
    void load();
    if (!usePeopleStore.getState().loaded) void usePeopleStore.getState().load();
  }, [load]);
  const current = items.find((entry) => entry.id === id);
  const filtered = Boolean(filter.actor || filter.area || filter.target);

  return (
    <Page testId="audit-page">
      <PageHeader title="Audit log" sub="Who changed what, when and from where. Every command Yard runs on this server is here." />
      <ErrorLine message={error} />
      <form
        role="search"
        aria-label="Filter the audit log"
        className="flex flex-wrap items-end gap-2.5"
        onSubmit={(event) => {
          event.preventDefault();
          void setFilter({ ...filter, target: target.trim() || undefined });
        }}
      >
        <div className="w-[180px]">
          <SelectField label="Person" value={filter.actor ?? ''} onChange={(e) => void setFilter({ ...filter, actor: e.target.value || undefined })}>
            <option value="">Everyone</option>
            <option value="system">Yard itself</option>
            {people
              .filter((p) => p.role === 'admin')
              .map((p) => (
                <option key={p.id} value={`user:${p.id}`}>
                  {p.name || p.linuxName}
                </option>
              ))}
          </SelectField>
        </div>
        <div className="w-[180px]">
          <SelectField label="Area" value={filter.area ?? ''} onChange={(e) => void setFilter({ ...filter, area: e.target.value || undefined })}>
            <option value="">Everything</option>
            {AUDIT_AREAS.map((area) => (
              <option key={area.value} value={area.value}>
                {area.label}
              </option>
            ))}
          </SelectField>
        </div>
        <div className="min-w-[200px] flex-1">
          <TextField label="Target contains" value={target} onChange={(e) => setTarget(e.target.value)} placeholder="a disk, app or share name" />
        </div>
        <button type="submit" className={OUTLINE_BUTTON}>
          Filter
        </button>
        {filtered ? (
          <button
            type="button"
            className={OUTLINE_BUTTON}
            onClick={() => {
              setTarget('');
              void setFilter({});
            }}
          >
            Clear filters
          </button>
        ) : null}
      </form>
      <Card label="Audit log">
        {items.length === 0 ? (
          <p className="text-[13px] text-[var(--ink-2)]">{!loaded ? 'Reading the audit log…' : filtered ? 'Nothing in the audit log matches these filters.' : 'Nothing in the audit log yet.'}</p>
        ) : (
          <Table label="Audit log entries" columns={COLUMNS} headers={['Action', 'Target', 'Person', 'When']} minWidth={640}>
            {items.map((entry) => (
              <Row key={entry.id} selected={entry.id === id} onOpen={() => select(entry.id)} testId={`audit-${entry.id}`}>
                <NameCell title={<span className="font-mono text-[12.5px]">{entry.action}</span>} meta={detailText(entry.detail) || undefined} onOpen={() => select(entry.id)} />
                <Cell className="truncate text-[var(--ink-2)]">{entry.target || '—'}</Cell>
                <Cell className="truncate">{who(entry)}</Cell>
                <Cell className="text-xs text-[var(--ink-2)]">
                  <time dateTime={entry.created}>{formatDateTime(entry.created)}</time>
                </Cell>
              </Row>
            ))}
          </Table>
        )}
        {next ? (
          <button type="button" className={`${OUTLINE_BUTTON} self-start`} disabled={loadingMore} onClick={() => void loadMore()}>
            {loadingMore ? 'Loading…' : 'Show older'}
          </button>
        ) : null}
      </Card>
      {current ? (
        <PanelContent title="Audit entry">
          <AuditPanel entry={current} />
        </PanelContent>
      ) : null}
    </Page>
  );
}
