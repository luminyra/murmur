import assert from "node:assert/strict";
import { test } from "node:test";

import type { AppRules, Limits } from "./api.ts";
import { badLimit, codeName, goodPath, limitsDraft, limitsOf, moved, rulesFor, turned } from "./rules.ts";

const rate = (max: number, seconds: number) => ({ max, windowSeconds: String(seconds) });
const limits: Limits = { posts: rate(30, 3600), comments: rate(60, 600), reactions: rate(0, 90), subscriptions: rate(5, 172_800), reports: rate(1, 90) };
const rules: AppRules = { machines: true, userSubscriptions: true, attachmentPrefix: "{author}/", reactions: [{ name: "like", private: false }], reportsEnabled: true, reportKinds: ["spam"], limits };

test("a save sends every rule, those that were changed and those that were not", () => {
  assert.deepEqual(rulesFor(rules, { machines: false }, false), { ...rules, machines: false });
  // What a later murmur sends goes back too.
  assert.deepEqual(rulesFor({ ...rules, later: 1 } as AppRules, {}, false), { ...rules, later: 1 });
});

test("an app without rules in use gets the usual limits, and not none", () => {
  const { limits: _, ...rest } = rules;
  assert.deepEqual(rulesFor(rules, {}, true), rest);
  assert.deepEqual(rulesFor(rules, { limits }, true), rules);
});

test("a limit is typed in the largest unit that fits", () => {
  const draft = limitsDraft(limits);
  assert.deepEqual(draft.posts, { on: true, max: "30", every: "1", unit: "hour" });
  assert.deepEqual(draft.subscriptions, { on: true, max: "5", every: "2", unit: "day" });
  assert.deepEqual(draft.reports, { on: true, max: "1", every: "90", unit: "second" });
  // One that there is not begins with the usual one.
  assert.deepEqual(draft.reactions, { on: false, max: "300", every: "10", unit: "minute" });
  assert.deepEqual(limitsOf(draft, limits), limits);
});

test("no limit is a zero, and a limit that is typed its number and time", () => {
  const draft = limitsDraft(limits);
  const next = limitsOf({ ...draft, posts: { ...draft.posts, on: false }, reactions: { on: true, max: " 7 ", every: "3", unit: "day" } }, limits);
  assert.deepEqual(next, { ...limits, posts: rate(0, 3600), reactions: rate(7, 259_200) });
});

test("a limit is a whole number, and its time at most 31 days", () => {
  const l = { on: true, max: "1", every: "31", unit: "day" } as const;
  assert.equal(badLimit(l), undefined);
  assert.equal(badLimit({ ...l, every: "32" }), "tooLong");
  assert.equal(badLimit({ ...l, every: "" }), "every");
  for (const max of ["", "0", "1.5", "-2", "many", "2147483648"]) assert.equal(badLimit({ ...l, max }), "max", max);
  assert.equal(badLimit({ ...l, on: false, max: "" }), undefined);
});

test("what a change of reactions does to those that were set is told", () => {
  const before = [{ name: "like", private: false }, { name: "save", private: true }, { name: "want", private: false }];
  assert.deepEqual(turned(before, [{ name: "want", private: true }, { name: "save", private: false }, { name: "new", private: true }]), { gone: ["like"], opened: ["save"], hidden: ["want"] });
  assert.deepEqual(turned(before, moved(before, 2, -1)), { gone: [], opened: [], hidden: [] });
});

test("reactions change places", () => {
  assert.deepEqual(moved(["a", "b", "c"], 0, 1), ["b", "a", "c"]);
  assert.deepEqual(moved(["a", "b", "c"], 2, -1), ["a", "c", "b"]);
});

test("names and paths are those that murmur takes", () => {
  for (const good of ["like", "want_to_read", "a1", "a".repeat(32)]) assert.ok(codeName.test(good), good);
  for (const bad of ["", "Like", "1st", "_x", "a-b", "a b", "a".repeat(33)]) assert.ok(!codeName.test(bad), bad);
  for (const good of ["", "{author}/", "users/{author}/posts/"]) assert.ok(goodPath(good), good);
  for (const bad of ["{user}/", "a b/", "{author", "x".repeat(257), "字".repeat(86)]) assert.ok(!goodPath(bad), bad);
});
