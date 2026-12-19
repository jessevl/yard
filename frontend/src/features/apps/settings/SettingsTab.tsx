/**
 * @file SettingsTab.tsx
 * @description App detail's Settings tab: the app's Storage (App data and Files, each with its disk and a Move…), the update policy, then each container's restart policy, limits, ports, folders, devices, environment with masked secrets, and yard.* labels, and the variables the compose file takes from .env. It edits the same draft as the Compose tab through the server's settings endpoint, so nothing runs until "Save and redeploy"; the redeploy's progress replaces the form like in the Compose tab. Apps Yard did not start have no compose file here and say so.
 * Used by: AppDetailPage.
 */
import { useEffect, useState } from 'react';
import type { App, UpdatePolicy } from '@/api';
import { useComposeStore } from '@/stores/composeStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { Card, CardHeader } from '@/ui/Card';
import { Segmented } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine } from '@/ui/Page';
import { NotInYard } from '../NotInYard';
import { DeployProgress } from '../compose/DeployProgress';
import { Variable } from '../compose/FoundPanel';
import { SaveBar } from '../compose/SaveBar';
import { useAnalysis } from '../compose/useAnalysis';
import { POLICIES, policyText } from '../updates/updateText';
import { PictureCard } from './PictureCard';
import { ServiceSettingsCard } from './ServiceSettingsCard';
import { StorageCard } from './StorageCard';
import { useSettingsDraft } from './useSettingsDraft';

function UpdatePolicyCard({ app }: { app: App }) {
  const state = useUpdatesStore((s) => s.states[app.slug]);
  const [problem, setProblem] = useState<string | null>(null);
  useEffect(() => {
    void useUpdatesStore.getState().loadState(app.slug);
  }, [app.slug]);
  const policy = state?.policy ?? 'ask';
  return (
    <Card label="Update policy">
      <CardHeader title="Updates" />
      <div className="flex flex-wrap items-center gap-3">
        <span className="text-[13px] font-medium text-[var(--ink)]">Update policy</span>
        <Segmented label="Update policy" value={policy} options={POLICIES.map((p) => ({ value: p.value, label: p.label }))} onChange={(next: UpdatePolicy) => void useUpdatesStore.getState().setPolicy(app.slug, next).then(setProblem)} />
      </div>
      <p className="text-[12.5px] text-[var(--ink-2)]">{app.source ? policyText(policy) : 'Yard keeps a policy only for apps it deployed or adopted.'}</p>
      <ErrorLine message={problem} />
    </Card>
  );
}

function VariablesCard() {
  const analysis = useComposeStore((s) => s.analysis);
  const edits = useComposeStore((s) => s.edits);
  const base = useComposeStore((s) => s.base);
  const variables = analysis?.variables ?? [];
  if (variables.length === 0) return null;
  return (
    <Card label="Variables from .env">
      <CardHeader title="Variables from .env" meta={`${variables.length}`} />
      <p className="text-[12.5px] text-[var(--ink-2)]">Values the compose file takes as ${'{NAME}'}. Yard keeps secrets sealed and never shows them; type a new value, or ask for a random one.</p>
      <ul className="flex flex-col gap-2">
        {variables.map((v) => (
          <Variable key={v.name} variable={v} edit={edits[v.name]} held={base.some((e) => e.name === v.name && (e.masked || e.value !== ''))} onEdit={(name, edit) => useComposeStore.getState().editVariable(name, edit)} />
        ))}
      </ul>
    </Card>
  );
}

export function SettingsTab({ app }: { app: App }) {
  const s = useComposeStore();
  const draft = useSettingsDraft(app.slug);
  // Bumped when the draft is replaced from outside (revert, a finished redeploy) so the cards start from the new text.
  const [version, setVersion] = useState(0);
  useAnalysis();

  useEffect(() => {
    if (app.managed) void useComposeStore.getState().loadApp(app.slug);
    return () => useComposeStore.getState().reset();
  }, [app.slug, app.managed]);

  if (!app.managed) return <NotInYard app={app} what="settings" />;
  if (s.slug !== app.slug || s.loading) {
    return (
      <EmptyState kind="search" size="compact">
        Reading the app’s settings…
      </EmptyState>
    );
  }
  if (s.loadError) return <NotInYard app={app} what="settings" />;
  if (s.deploy) {
    return (
      <DeployProgress
        jobId={s.deploy.jobId}
        compose={s.deploy.compose}
        title={`Redeploying ${app.name}`}
        onOpen={() => {
          void useComposeStore.getState().loadApp(app.slug);
          setVersion((v) => v + 1);
        }}
        onBack={() => useComposeStore.setState({ deploy: null })}
      />
    );
  }

  return (
    <div className="flex flex-col gap-4" data-testid="settings-tab">
      <SaveBar name={app.name} intro="Changes here are collected and applied together when you save: Yard saves your changes and restarts the app. Containers whose settings did not change are left alone." onRevert={() => void draft.refresh().then(() => setVersion((v) => v + 1))} />
      <ErrorLine message={draft.error} />
      {draft.reformatted ? <p className="text-[12.5px] text-[var(--ink-2)]">A change had to tidy the compose file into Yard's layout (two-space indents, no blank lines between blocks). Comments stay. Revert undoes it.</p> : null}
      <PictureCard app={app} />
      <StorageCard app={app} />
      <UpdatePolicyCard app={app} />
      {draft.services === null ? (
        <EmptyState kind="search" size="compact">
          Reading the compose file…
        </EmptyState>
      ) : (
        draft.services.map((service) => <ServiceSettingsCard key={`${service.name}-${version}`} service={service} change={draft.change} app={app} />)
      )}
      <VariablesCard key={`vars-${version}`} />
    </div>
  );
}
