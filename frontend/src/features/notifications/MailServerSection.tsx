/**
 * @file MailServerSection.tsx
 * @description The mail server of the notification settings, inside its opened row (Frameer's select and segmented choice, the settings kit's fields): pick a provider (Gmail, Outlook or Microsoft 365, Fastmail, iCloud, or another server) and only the sign-in is left to fill; the server, port and encryption are filled for a known provider and shown (to change) only for "another server".
 * Used by: NotificationSettingsPage.
 */
import { useState } from "react";
import { useId } from "react";
import Select from "@frameer/components/ui/Select";
import { Segmented } from "@frameer/components/ui/Segmented";
import { Field } from "@/ui/settings/Field";
import { SecretInput } from "./fields";
import {
  presetById,
  presetOf,
  SMTP_PRESETS,
  type PresetId,
} from "./smtpPresets";
import type { SettingsForm } from "./settingsForm";

type Smtp = SettingsForm["smtp"];

export function MailServerSection({
  smtp,
  onChange,
  fromError,
}: {
  smtp: Smtp;
  onChange: (change: (smtp: Smtp) => Smtp) => void;
  fromError?: string | null;
}) {
  const [choice, setChoice] = useState<PresetId | "">(
    presetOf(smtp.host) ?? "",
  );
  const preset = choice ? presetById(choice) : null;
  const id = useId();

  const pick = (id: PresetId | "") => {
    setChoice(id);
    if (id === "") return;
    const next = presetById(id);
    onChange((s) =>
      id === "custom"
        ? { ...s, tls: s.tls }
        : { ...s, host: next.host, port: String(next.port), tls: next.tls },
    );
  };
  const typeUser = (username: string) => onChange((s) => ({ ...s, username }));

  return (
    <div className="flex flex-col gap-3">
      <div className="flex min-w-0 flex-col gap-1.5">
        <span id={`${id}-provider`} className="text-[12.5px] font-medium text-[var(--ink-2)]">
          Mail provider
        </span>
        <Select
          aria-labelledby={`${id}-provider`}
          aria-describedby={`${id}-provider-help`}
          value={choice}
          onChange={(value) => pick(value as PresetId | "")}
          placeholder="Choose a provider…"
          options={SMTP_PRESETS.map((p) => ({ value: p.id, label: p.label }))}
          fullWidth
        />
        <p id={`${id}-provider-help`} className="text-[12px] text-[var(--ink-2)]">
          {preset?.help ?? "Choose where your e-mail lives. Yard fills in the server for you."}
        </p>
      </div>
      {preset ? (
        <>
          {choice === "custom" ? (
            <>
              <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(220px,1fr))]">
                <Field
                  label="Server"
                  placeholder="smtp.example.com"
                  value={smtp.host}
                  onChange={(host) => onChange((s) => ({ ...s, host }))}
                />
                <Field
                  label="Port"
                  inputMode="numeric"
                  placeholder="587"
                  value={smtp.port}
                  onChange={(port) =>
                    onChange((s) => ({ ...s, port: port.replace(/\D/g, "") }))
                  }
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <span className="text-[12.5px] font-medium text-[var(--ink-2)]">
                  Encryption
                </span>
                <div>
                  <Segmented
                    label="Encryption"
                    value={smtp.tls}
                    onChange={(tls) => onChange((s) => ({ ...s, tls }))}
                    options={[
                      { id: "starttls", label: "STARTTLS (587)" },
                      { id: "tls", label: "TLS (465)" },
                    ]}
                  />
                </div>
              </div>
            </>
          ) : (
            <p className="text-xs text-[var(--ink-2)]">
              Yard uses {preset.host}, port {preset.port}, with{" "}
              {preset.tls === "tls" ? "TLS" : "STARTTLS"}.
            </p>
          )}
          <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(220px,1fr))]">
            <Field
              label="Your e-mail address (user name)"
              autoComplete="off"
              value={smtp.username}
              onChange={typeUser}
            />
            <SecretInput
              label="Password"
              field={smtp.password}
              onChange={(password) => onChange((s) => ({ ...s, password }))}
            />
            <Field
              label="Send from"
              type="email"
              placeholder={smtp.username || "you@your-provider.com"}
              help="Empty sends from your user name, when that is an e-mail address."
              error={fromError}
              value={smtp.fromAddress}
              onChange={(fromAddress) =>
                onChange((s) => ({ ...s, fromAddress }))
              }
            />
            <Field
              label="Sender name"
              placeholder="Yard"
              value={smtp.fromName}
              onChange={(fromName) => onChange((s) => ({ ...s, fromName }))}
            />
          </div>
        </>
      ) : null}
    </div>
  );
}
