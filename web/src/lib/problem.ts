// problem reads an error of murmur: problem details, with the reason in their
// type or in an ErrorInfo of their details.
export function problem(text: string): { message: string; reason: string } {
  try {
    const v = JSON.parse(text);
    const reasons = [v?.type, ...(Array.isArray(v?.details) ? v.details.map((d: { reason?: unknown }) => d?.reason) : [])];
    const reason = reasons.map((r) => /MURMUR_[A-Z_]+$/.exec(String(r ?? ""))?.[0]).find(Boolean) ?? "";
    return { message: String(v?.detail || v?.title || v?.message || text), reason };
  } catch {
    // Not murmur's own answer, such as a proxy's.
    return { message: text.trim(), reason: "" };
  }
}

// What murmur says of something that was entered, by how it begins after the
// name of the field, and under which key of "invalid" the locales say it.
const known = {
  app_id: [["must be the app's ID", "appId"], ["is the app that operators", "operatorsApp"], ["is of no app", "noSuchApp"], ["is of an app whose settings", "repairFirst"]],
  attachment_prefix: [["", "filePath"]],
  reactions: [["", "reactions"]],
  report_kinds: [["", "reportKinds"]],
  name: [["is of one too many", "tooManyKeys"], ["must be 1 to 64", "keyName"]],
  key: [["must be one of", "wardKeyForm"], ["is not one", "wardKeyOther"]],
  url: [["is an address in an internal network", "internalAddress"], ["must be an http", "url"]],
  secret: [["must be a webhook secret", "signingSecret"]],
  previous_secret: [["must be a webhook secret", "signingSecret"]],
  events: [["", "events"]],
  words: [["must be text", "wordsSize"], ["must have a word", "wordsNone"], ["word is empty", "wordsEmpty"]],
} as const;
// What is wrong with a line of a word list, by how murmur ends the sentence.
const lines = [["invalid UTF-8", "lineText"], ["section header without ]", "lineHeading"], ["more than two columns", "lineColumns"], ["allowed word with a category", "lineAllowed"]] as const;

type Key<T> = T extends readonly (readonly [string, infer K])[] ? K : never;
export type InvalidKey = Key<(typeof known)[keyof typeof known]> | Key<typeof lines> | "line" | "limits" | "secretAgain";

export interface Told {
  field: string;
  // key is where the locales say it, or undefined for what they do not know.
  key?: InvalidKey;
  line?: number;
  // word is the one that is wrong, where murmur quotes it.
  word?: string;
}

// told reads a refusal of something that was entered: the name of the field, a
// colon and what is wrong with it, such as "words: syntax error: line 3: …".
export function told(detail: string): Told {
  const [, field = "", rest = ""] = /^([a-z_.]+): (.*)$/s.exec(detail) ?? [];
  if (field.startsWith("limits.")) return { field, key: "limits" };
  if (/stored secrets? (cannot be opened|of that name)/.test(rest)) return { field, key: "secretAgain" };
  const [, line, why] = field === "words" ? (/^syntax error: line (\d+): (.*)$/s.exec(rest) ?? []) : [];
  if (line) return { field, key: lines.find(([end]) => why.startsWith(end))?.[1] ?? "line", line: Number(line) };
  const says = Object.hasOwn(known, field) ? known[field as keyof typeof known] : [];
  const key = (says as readonly (readonly [string, InvalidKey])[]).find(([start]) => rest.startsWith(start))?.[1];
  return key === "wordsEmpty" ? { field, key, word: quoted(rest) } : { field, key };
}

// quoted is the text at the end of what murmur says, as Go quotes it.
function quoted(text: string): string {
  const [, q = '""'] = /("(?:[^"\\]|\\.)*")$/.exec(text) ?? [];
  try {
    return JSON.parse(q);
  } catch {
    return q.slice(1, -1);
  }
}
