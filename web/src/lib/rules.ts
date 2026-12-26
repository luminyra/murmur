import type { AppRules, Limits, Rate, ReactionKind } from "./api.ts";
import { inUnits, type Unit, units } from "./format.ts";

// What an operator enters of an app's rules, and what murmur takes. murmur
// checks a save itself; what is wrong here is only what can be said beside a
// field before asking.

export const maxReactions = 10;
export const maxReportKinds = 30;

// A name of a reaction, or of a reason to report.
export const codeName = /^[a-z][a-z0-9_]{0,31}$/;

// What starts the keys of users' files holds {author} and no other braces or
// spaces.
export const goodPath = (path: string) => new TextEncoder().encode(path).length <= 256 && !/[{} ]/.test(path.replaceAll("{author}", ""));

// Turned are the reactions with which a save does something to what users set
// before.
export interface Turned {
  gone: string[];
  opened: string[];
  hidden: string[];
}

export function turned(before: ReactionKind[], now: ReactionKind[]): Turned {
  const out: Turned = { gone: [], opened: [], hidden: [] };
  for (const was of before) {
    const is = now.find((r) => r.name === was.name);
    if (!is) out.gone.push(was.name);
    else if (was.private && !is.private) out.opened.push(was.name);
    else if (!was.private && is.private) out.hidden.push(was.name);
  }
  return out;
}

// moved is a list with one of its items a place up or down.
export function moved<T>(list: T[], from: number, by: 1 | -1): T[] {
  const next = [...list];
  const [item] = next.splice(from, 1);
  next.splice(from + by, 0, item);
  return next;
}

export type LimitName = keyof Limits;
export const limitNames: LimitName[] = ["posts", "comments", "reactions", "subscriptions", "reports"];

// The limits that murmur gives a new app, from which one starts that had none.
const usual: Record<LimitName, [max: number, seconds: number]> = { posts: [30, 3600], comments: [60, 600], reactions: [300, 600], subscriptions: [200, 3600], reports: [20, 3600] };

// LimitDraft is a limit as it is typed.
export interface LimitDraft {
  on: boolean;
  max: string;
  every: string;
  unit: Unit;
}
export type LimitsDraft = Record<LimitName, LimitDraft>;

const drafted = (on: boolean, max: number, seconds: number): LimitDraft => {
  const { count, unit } = inUnits(seconds);
  return { on, max: String(max), every: String(count), unit };
};

export function limitsDraft(limits: Limits): LimitsDraft {
  const one = (name: LimitName) => {
    const { max, windowSeconds } = limits[name];
    return max > 0 ? drafted(true, max, Number(windowSeconds)) : drafted(false, ...usual[name]);
  };
  return Object.fromEntries(limitNames.map((n) => [n, one(n)])) as LimitsDraft;
}

const longest = 31 * units.day;
const whole = (text: string) => (/^\d+$/.test(text.trim()) ? Number(text) : 0);

// badLimit says which part of a limit cannot be.
export function badLimit(l: LimitDraft): "max" | "every" | "tooLong" | undefined {
  if (!l.on) return undefined;
  const [max, every] = [whole(l.max), whole(l.every)];
  if (max < 1 || max > 2 ** 31 - 1) return "max";
  if (every < 1) return "every";
  return every * units[l.unit] > longest ? "tooLong" : undefined;
}

// limitsOf is what murmur takes. A limit that is not changed is as it was sent.
export function limitsOf(draft: LimitsDraft, before: Limits): Limits {
  const same = limitsDraft(before);
  const one = (name: LimitName): Rate => {
    const l = draft[name];
    if (JSON.stringify(l) === JSON.stringify(same[name])) return before[name];
    if (!l.on) return { ...before[name], max: 0 };
    return { max: whole(l.max), windowSeconds: String(whole(l.every) * units[l.unit]) };
  };
  return Object.fromEntries(limitNames.map((n) => [n, one(n)])) as Limits;
}

// rulesFor is the rules that a save sends: all of them, those that are shown
// with what was changed. Of an app that has none in use the limits are left
// out, which gives it the usual ones and not none.
export function rulesFor(rules: AppRules, change: Partial<AppRules>, stopped: boolean): Partial<AppRules> {
  const { limits, ...rest } = { ...rules, ...change };
  return stopped && !change.limits ? rest : { ...rest, limits };
}
