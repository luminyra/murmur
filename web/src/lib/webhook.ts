import type { WebhookSettings } from "./api.ts";

// How the webhook of an app is filled in: what murmur answers becomes a draft,
// and a draft what murmur takes. Its secrets are written and never read: the
// address, as it may hold one, and those that sign.

export const eventTypes = ["post.created", "post.deleted", "comment.created", "comment.deleted", "reaction.added", "report.created", "report.settled"] as const;
export type EventType = (typeof eventTypes)[number];

export const secretNames = ["url", "secret", "previous_secret"] as const;
export type SecretName = (typeof secretNames)[number];

export interface WebhookDraft {
  // settings are those that are no secret, with any that the page does not
  // know, but for the events.
  settings: Record<string, string>;
  // events is what is taken, with commas between, or null for all.
  events: string | null;
  // secrets are the new ones, and kept the names of those that stay.
  secrets: Record<string, string>;
  kept: string[];
}

type Saved = Pick<WebhookSettings, "settings" | "secretHints" | "problem">;

// lost says that murmur cannot open the stored secrets any more, so that none
// can stay. murmur tells it only in words.
export const lost = (w: Pick<WebhookSettings, "problem">) => w.problem.includes("cannot be opened");

export function webhookDraft(w: Saved): WebhookDraft {
  const { events = "", ...settings } = w.settings;
  return { settings, events: events.trim() || null, secrets: {}, kept: lost(w) ? [] : Object.keys(w.secretHints).sort() };
}

// eventsOf reads a list of events: those that it takes, also by a prefix such
// as comment.*, and what the console does not know.
export function eventsOf(text: string): { on: EventType[]; other: string[] } {
  const given = text.split(",").map((v) => v.trim()).filter(Boolean);
  const takes = (g: string, type: string) => g === type || (g.endsWith("*") && type.startsWith(g.slice(0, -1)));
  return { on: eventTypes.filter((type) => given.some((g) => takes(g, type))), other: given.filter((g) => !eventTypes.some((type) => takes(g, type))) };
}

// withEvents writes the events that were picked in place of those of text, and
// keeps what the console does not know.
export const withEvents = (text: string, on: string[]) => [...on, ...eventsOf(text).other].join(", ");

// withSecret types a secret. An empty one is none.
export function withSecret(d: WebhookDraft, name: SecretName, value: string): WebhookDraft {
  const { [name]: _, ...secrets } = d.secrets;
  return { ...d, secrets: value ? { ...secrets, [name]: value } : secrets };
}
export const keeping = (d: WebhookDraft, name: SecretName, on: boolean): WebhookDraft => ({ ...d, kept: on ? [...d.kept, name].sort() : d.kept.filter((n) => n !== name) });

export type Mistake = "required" | "url" | "signing" | "pick";

function signs(secret: string): boolean {
  try {
    return atob(secret.replace(/^whsec_/, "")).length >= 16;
  } catch {
    return false;
  }
}

export function mistakes(d: WebhookDraft): Partial<Record<SecretName | "events", Mistake>> {
  const out: Partial<Record<SecretName | "events", Mistake>> = {};
  const typed = (name: SecretName) => (d.secrets[name] ?? "").trim();
  for (const name of ["url", "secret"] as const) if (!typed(name) && !d.kept.includes(name)) out[name] = "required";
  if (typed("url") && !/^https?:\/\/[^\s/]+/i.test(typed("url"))) out.url = "url";
  for (const name of ["secret", "previous_secret"] as const) if (typed(name) && !signs(typed(name))) out[name] = "signing";
  if (d.events === "") out.events = "pick";
  return out;
}

// webhookOf is what murmur takes: every setting, the new secrets, and the names
// of those that stay.
export function webhookOf(d: WebhookDraft): { settings: Record<string, string>; secrets: Record<string, string>; keepSecrets: string[] } {
  const secrets = Object.fromEntries(Object.entries(d.secrets).map(([k, v]) => [k, v.trim()]).filter(([, v]) => v));
  return { settings: { ...d.settings, ...(d.events && { events: d.events }) }, secrets, keepSecrets: d.kept.filter((n) => !(n in secrets)) };
}

// risks are what a save does to a receiver that is set up already: one that
// has the old secret alone refuses what is signed with another.
export function risks(d: WebhookDraft, saved: WebhookSettings): ("newSecret" | "previousGone")[] {
  if (saved.revision === "0" || lost(saved)) return [];
  const { secrets, keepSecrets } = webhookOf(d);
  const has = (name: string) => name in saved.secretHints;
  return [
    ...(has("secret") && secrets.secret && !secrets.previous_secret ? (["newSecret"] as const) : []),
    ...(has("previous_secret") && !secrets.previous_secret && !keepSecrets.includes("previous_secret") ? (["previousGone"] as const) : []),
  ];
}

// signingSecret makes a secret that signs, as Standard Webhooks writes them.
export const signingSecret = () => `whsec_${btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32))))}`;
