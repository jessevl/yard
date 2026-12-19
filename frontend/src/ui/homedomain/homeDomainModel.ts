/**
 * @file homeDomainModel.ts
 * @description The pure parts of the home domain screens: the guided providers' "where to get the token" steps, the order of the provider picker, and the status checklist (what is done, what is pending, what needs a person) with whether it is still worth polling.
 * Used by: stations, SheetAccess, SheetDomain, AddressesBlock.
 */
import type { HomeDomainStatus, HomeProvider } from "@/api";
import type { Tone } from "@/ui/status";

/** Where to get the credentials, for the six guided providers. Their field labels and help come from the registry. */
export const GUIDES: Record<string, string[]> = {
  infomaniak: ["Manager → Developer → API tokens; scopes domain:read, dns:read, dns:write."],
  cloudflare: ["My profile → API tokens → “Edit zone DNS” template, for your domain’s zone."],
  desec: ["Token management → new token; the defaults are enough."],
  hetzner: ["DNS Console → API tokens → create an access token."],
  ovh: ["api.ovh.com/createToken: allow GET, POST, PUT, DELETE on /domain/zone/*."],
  transip: ["Account → API → add a key pair; allow this server’s address."],
};

/** Guided providers first (in the registry's order), then the rest under "More providers". */
export function splitProviders(providers: readonly HomeProvider[]): {
  guided: HomeProvider[];
  more: HomeProvider[];
} {
  const guided = providers.filter((p) => p.guided);
  return { guided, more: providers.filter((p) => !guided.includes(p)) };
}

export function stepsOf(provider: HomeProvider): string[] {
  return GUIDES[provider.id] ?? provider.steps ?? [];
}

export type CheckId = "public" | "router" | "cert" | "tailscale" | "apps";
export type CheckTone = Extract<
  Tone,
  "ok" | "warn" | "bad" | "info" | "neutral"
>;

export interface Check {
  id: CheckId;
  title: string;
  tone: CheckTone;
  /** The chip's word. */
  word: string;
  /** What it means, in a sentence. */
  detail: string;
  /** Still being waited for: the card keeps polling. */
  pending: boolean;
}

function day(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime())
    ? iso
    : date.toLocaleDateString(undefined, {
        year: "numeric",
        month: "short",
        day: "numeric",
      });
}

/** The four steps after saving, each green, waiting, or needing the person. */
export function checklistOf(st: HomeDomainStatus): Check[] {
  const { record, cert, tailscale } = st;
  const manual = record.state === "manual" || record.state === "error";
  const pub: Check = record.publicResolves
    ? {
        id: "public",
        title: "The name is on public DNS",
        tone: "ok",
        word: "Visible",
        detail: `*.${st.domain} points at ${record.value || "this box"}.`,
        pending: false,
      }
    : manual
      ? {
          id: "public",
          title: "The name is on public DNS",
          tone: "warn",
          word: "Add it by hand",
          detail:
            record.state === "error" && record.error
              ? `${st.providerLabel} said: ${record.error}`
              : `${st.providerLabel} cannot write this record.`,
          pending: false,
        }
      : {
          id: "public",
          title: "The name is on public DNS",
          tone: "info",
          word: "Waiting",
          detail: "Yard writes the record and checks it.",
          pending: true,
        };

  const problems = record.nameProblems ?? [];
  const router: Check =
    record.routerResolves && problems.length > 0
      ? {
          id: "router",
          title: "Your router hands the name out",
          tone: "warn",
          word:
            problems.length === 1
              ? "1 name differs"
              : `${problems.length} names differ`,
          detail: [
            record.nameHint ||
              `${problems[0]?.name} resolves to another address.`,
            ...problems.map(
              (p) =>
                `${p.name}: router ${p.routerAnswer || "no answer"}, internet ${p.publicAnswer || "no answer"}.`,
            ),
            record.cacheNote,
          ]
            .filter(Boolean)
            .join(" "),
          pending: false,
        }
      : record.routerResolves
        ? {
            id: "router",
            title: "Your router hands the name out",
            tone: "ok",
            word: "Works",
            detail: "Devices at home can look the name up.",
            pending: false,
          }
        : record.publicResolves
          ? {
              id: "router",
              title: "Your router hands the name out",
              tone: "warn",
              word: "Blocked",
              detail:
                record.rebindingHint ||
                "Your router blocks home addresses; allow the domain in its rebinding setting.",
              pending: false,
            }
          : {
              id: "router",
              title: "Your router hands the name out",
              tone: "neutral",
              word: "After DNS",
              detail: "Checked once public DNS answers.",
              pending: !manual,
            };

  let certCheck: Check;
  if (cert.state === "production")
    certCheck = {
      id: "cert",
      title: "Certificate",
      tone: "ok",
      word: "Valid",
      detail: cert.validUntil
        ? `Valid until ${day(cert.validUntil)}; renews itself.`
        : "Issued; renews itself.",
      pending: false,
    };
  else if (cert.state === "staging")
    certCheck = {
      id: "cert",
      title: "Certificate",
      tone: "info",
      word: "Test issued",
      detail: "The test worked; the real one follows.",
      pending: true,
    };
  else if (cert.state === "error")
    certCheck = {
      id: "cert",
      title: "Certificate",
      tone: "bad",
      word: "Failed",
      detail: cert.error || "The certificate authority did not issue it.",
      pending: false,
    };
  else
    certCheck = {
      id: "cert",
      title: "Certificate",
      tone: "info",
      word: "Asking",
      detail:
        "Yard asks Let’s Encrypt for one certificate.",
      pending: !manual,
    };

  let ts: Check;
  if (!tailscale.running)
    ts = {
      id: "tailscale",
      title: "Tailscale route",
      tone: "neutral",
      word: "Not connected",
      detail:
        "Optional: names also work away from home.",
      pending: false,
    };
  else if (tailscale.advertised && tailscale.approved)
    ts = {
      id: "tailscale",
      title: "Tailscale route",
      tone: "ok",
      word: "Approved",
      detail: "The names work on your tailnet too.",
      pending: false,
    };
  else if (tailscale.advertised)
    ts = {
      id: "tailscale",
      title: "Tailscale route",
      tone: "warn",
      word: "Approve it",
      detail:
        "Approve this box’s route in the Tailscale admin; a new address needs it again.",
      pending: true,
    };
  else
    ts = {
      id: "tailscale",
      title: "Tailscale route",
      tone: tailscale.error ? "bad" : "info",
      word: tailscale.error ? "Failed" : "Offering",
      detail:
        tailscale.error || "Yard offers this box’s address.",
      pending: !tailscale.error,
    };

  return [pub, router, certCheck, ts];
}

/** Poll while any step is waiting on something that changes by itself. */
export function stillPending(st: HomeDomainStatus): boolean {
  return st.configured && checklistOf(st).some((c) => c.pending);
}

/** The last item: the suite apps use the domain's names. Green once nothing is pending; otherwise it says what a switch costs. */
export function appsCheck(st: HomeDomainStatus): Check {
  const names = st.appsPending.map((a) => a.name);
  if (names.length === 0)
    return {
      id: "apps",
      title: "Apps use the new names",
      tone: "ok",
      word: "Done",
      detail: "Every app uses its new name.",
      pending: false,
    };
  return {
    id: "apps",
    title: "Apps use the new names",
    tone: "warn",
    word: "Switch needed",
    detail: `${names.join(", ")} ${names.length === 1 ? "has" : "have"} not switched yet.`,
    pending: false,
  };
}
