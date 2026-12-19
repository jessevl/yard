/**
 * @file EnvEditor.tsx
 * @description One service's environment in the Settings tab: plain variables are name and value; a secret (a name with KEY, SECRET, TOKEN, PASS or SALT) shows "Set" and never its value, with Replace (type a new one) and Generate (Yard makes a random one when the app is saved). A replaced or generated secret is written into .env, which Yard seals, and the compose file only refers to it as ${NAME}. Changes are sent when a row loses focus, is added or is removed.
 * Used by: ServiceSettingsCard.
 */
import { useState } from 'react';
import type { EnvSetting } from '@/api';
import { INPUT_CLASS } from '@/ui/fields';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { AddButton, RemoveButton } from './ListEditors';
import { isSecretName, newEnvRow, rowsOf, sendableRows, type EnvRow } from './settingsText';

const CELL = `${INPUT_CLASS} h-8`;

export function EnvEditor({ service, env, save }: { service: string; env: readonly EnvSetting[]; save: (rows: EnvRow[]) => Promise<string | null> }) {
  const [rows, setRows] = useState<EnvRow[]>(() => rowsOf(env));
  const [problem, setProblem] = useState<string | null>(null);
  const commit = (next: EnvRow[]) => void save(sendableRows(next)).then(setProblem);
  const patch = (index: number, p: Partial<EnvRow>) => setRows((r) => r.map((row, i) => (i === index ? { ...row, ...p } : row)));
  const apply = (index: number, p: Partial<EnvRow>) => {
    const next = rows.map((row, i) => (i === index ? { ...row, ...p } : row));
    setRows(next);
    commit(next);
  };

  return (
    <div className="flex flex-col gap-2" data-testid={`env-${service}`}>
      {rows.length === 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">No environment variables are set in the compose file.</p> : null}
      {rows.map((row, index) => {
        const secret = row.isNew ? isSecretName(row.name.trim()) : row.secret;
        const held = secret && !row.isNew && row.mode === 'keep';
        return (
          <div key={index} className="flex flex-wrap items-center gap-2" data-testid={`env-row-${row.name || index}`}>
            {row.isNew ? (
              <input aria-label={`${service} new variable name`} className={`${CELL} flex-[1_1_150px] font-mono text-[12.5px]`} placeholder="NAME" value={row.name} onChange={(e) => patch(index, { name: e.target.value })} onBlur={() => commit(rows)} />
            ) : (
              <span className="min-w-0 flex-[1_1_150px] truncate font-mono text-[12.5px] text-[var(--ink)]" title={row.ref && row.ref !== row.name ? `Value kept in .env as ${row.ref}` : undefined}>
                {row.name}
              </span>
            )}
            {held ? (
              <>
                <span className="flex-[2_1_160px] text-[12.5px] text-[var(--ink-2)]">Set{row.ref ? ` · kept in .env as ${row.ref}` : ' in the compose file'}. The value is never shown.</span>
                <button type="button" className={`${OUTLINE_BUTTON} h-8`} aria-label={`Replace ${row.name} of ${service}`} onClick={() => patch(index, { mode: 'replace', value: '' })}>
                  Replace
                </button>
                <button type="button" className={`${OUTLINE_BUTTON} h-8`} aria-label={`Generate a new ${row.name} for ${service}`} onClick={() => apply(index, { mode: 'generate' })}>
                  Generate
                </button>
              </>
            ) : row.mode === 'generate' ? (
              <>
                <span className="flex-[2_1_160px] text-[12.5px] text-[var(--ink-2)]">A random value is made when you save.</span>
                <button type="button" className={`${OUTLINE_BUTTON} h-8`} onClick={() => patch(index, { mode: 'replace', value: '' })}>
                  Type one instead
                </button>
              </>
            ) : (
              <>
                <input
                  aria-label={`${service} ${row.name || 'new variable'} value`}
                  type={secret ? 'password' : 'text'}
                  autoComplete="off"
                  className={`${CELL} flex-[2_1_160px]`}
                  placeholder={secret ? 'New value' : 'Value'}
                  value={row.value}
                  onChange={(e) => patch(index, { value: e.target.value })}
                  onBlur={() => commit(rows)}
                />
                {secret ? (
                  <button type="button" className={`${OUTLINE_BUTTON} h-8`} aria-label={`Generate ${row.name || 'a value'} for ${service}`} onClick={() => apply(index, { mode: 'generate', value: '' })}>
                    Generate
                  </button>
                ) : null}
              </>
            )}
            <RemoveButton
              label={`Remove ${row.name || 'variable'} from ${service}`}
              onClick={() => {
                const next = rows.filter((_, i) => i !== index);
                setRows(next);
                commit(next);
              }}
            />
          </div>
        );
      })}
      <AddButton onClick={() => setRows([...rows, newEnvRow()])}>Add a variable</AddButton>
      {problem ? (
        <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
          {problem}
        </p>
      ) : null}
    </div>
  );
}
