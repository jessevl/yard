/**
 * @file ActivityPage.tsx
 * @description The whole activity feed ("All activity"): what happened on the box, newest first, a page at a time. Each row shows when, its level, what happened, who did it and how often it repeated, and opens the entry in the side panel. Filters by level and by who (Yard, schedules, people) apply to the entries loaded so far. New entries arrive on the `activity` topic while the page is open.
 * Used by: the /activity route.
 */
import { useEffect, useState } from 'react';
import type { ActivityEntry } from '@/api';
import { formatDateTime } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { useTopic } from '@/lib/useTopic';
import { PanelContent } from '@frameer/shell/StageParts';
import { useActivityStore } from '@/stores/activityStore';
import { Card } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { SelectField } from '@/ui/fields';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { activityStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { ActivityPanel } from './ActivityPanel';
import { ACTOR_GROUPS, LEVELS, actorLabel, filterActivity, type ActivityFilter, type ActorGroup } from './activityText';

const COLUMNS = '60px minmax(0,1fr) 150px 160px';

export function ActivityPage() {
  const items = useActivityStore((s) => s.items);
  const next = useActivityStore((s) => s.next);
  const loaded = useActivityStore((s) => s.loaded);
  const loadingMore = useActivityStore((s) => s.loadingMore);
  const error = useActivityStore((s) => s.error);
  const loadMore = useActivityStore((s) => s.loadMore);
  const [filter, setFilter] = useState<ActivityFilter>({});
  const { id, select } = useSelectedRow();
  useEffect(() => {
    void useActivityStore.getState().load(50);
  }, []);
  useTopic<ActivityEntry>('activity', (entry) => useActivityStore.getState().applyEntry(entry));
  const shown = filterActivity(items, filter);
  const current = items.find((entry) => entry.id === id);
  const filtered = Boolean(filter.level || filter.actor);

  return (
    <Page testId="activity-page">
      <PageHeader title="Activity" sub="What happened on this server, newest first. Repeats within five minutes are counted on one line." />
      <ErrorLine message={error} />
      <form role="search" aria-label="Filter the activity" className="flex flex-wrap items-end gap-2.5" onSubmit={(event) => event.preventDefault()}>
        <div className="w-[180px]">
          <SelectField label="Level" value={filter.level ?? ''} onChange={(e) => setFilter({ ...filter, level: (e.target.value || undefined) as ActivityFilter['level'] })}>
            <option value="">All levels</option>
            {LEVELS.map((level) => (
              <option key={level.value} value={level.value}>
                {level.label}
              </option>
            ))}
          </SelectField>
        </div>
        <div className="w-[180px]">
          <SelectField label="Done by" value={filter.actor ?? ''} onChange={(e) => setFilter({ ...filter, actor: (e.target.value || undefined) as ActorGroup | undefined })}>
            <option value="">Anyone</option>
            {ACTOR_GROUPS.map((group) => (
              <option key={group.value} value={group.value}>
                {group.label}
              </option>
            ))}
          </SelectField>
        </div>
        {filtered ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={() => setFilter({})}>
            Clear filters
          </button>
        ) : null}
      </form>
      <Card label="Activity">
        {shown.length === 0 ? (
          <EmptyState kind="activity" size="compact" title={loaded ? (filtered ? 'Nothing matches' : 'Nothing yet') : undefined}>
            {!loaded ? 'Reading the activity log…' : filtered ? 'No loaded entry matches these filters. Older entries may; use Show older.' : 'Starts, stops, crashes and health changes of containers show here as they happen.'}
          </EmptyState>
        ) : (
          <Table label="Activity entries" columns={COLUMNS} headers={['Level', 'What happened', 'Done by', 'When']} minWidth={640}>
            {shown.map((entry) => (
              <Row key={entry.id} selected={entry.id === id} onOpen={() => select(entry.id)} testId={`activity-${entry.id}`}>
                <Cell>
                  <StatusChip status={activityStatus(entry.level)} iconOnly />
                </Cell>
                <NameCell title={entry.title} meta={[entry.count > 1 ? `${entry.count} times, last ${formatDateTime(entry.updated)}` : '', entry.detail].filter(Boolean).join(' · ') || undefined} onOpen={() => select(entry.id)} />
                <Cell className="truncate text-[var(--ink-2)]">{actorLabel(entry.actor)}</Cell>
                <Cell className="text-xs text-[var(--ink-2)]">
                  <time dateTime={entry.created}>{formatDateTime(entry.created)}</time>
                </Cell>
              </Row>
            ))}
          </Table>
        )}
        {next ? (
          <button type="button" className={`${OUTLINE_BUTTON} self-center`} disabled={loadingMore} onClick={() => void loadMore()}>
            {loadingMore ? 'Loading…' : 'Show older'}
          </button>
        ) : null}
      </Card>
      {current ? (
        <PanelContent title="Activity">
          <ActivityPanel entry={current} />
        </PanelContent>
      ) : null}
    </Page>
  );
}
