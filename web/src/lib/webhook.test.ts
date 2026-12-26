import assert from "node:assert/strict";
import { test } from "node:test";

import type { WebhookSettings } from "./api.ts";
import { eventsOf, eventTypes, keeping, mistakes, risks, signingSecret, webhookDraft, webhookOf, withEvents, withSecret } from "./webhook.ts";

const saved: WebhookSettings = { enabled: true, revision: "3", settings: { events: "post.*, report.created" }, secretHints: { url: "https://a.example/••••", secret: "••••Zk4=", previous_secret: "••••9aQ=" }, problem: "", updateTime: null };
const none: WebhookSettings = { ...saved, enabled: false, revision: "0", settings: {}, secretHints: {} };

test("a saved webhook comes back unchanged, its secrets by name alone", () => {
  const draft = webhookDraft(saved);
  assert.deepEqual(webhookOf(draft), { settings: saved.settings, secrets: {}, keepSecrets: ["previous_secret", "secret", "url"] });
  assert.deepEqual(mistakes(draft), {});
  assert.deepEqual(risks(draft, saved), []);
});

test("a setting that the page does not know is kept", () => {
  assert.deepEqual(webhookOf(webhookDraft({ ...saved, settings: { ...saved.settings, later: "x" } })).settings, { ...saved.settings, later: "x" });
});

test("a new secret takes the place of the saved one, and an empty one does not", () => {
  const draft = withSecret(webhookDraft(saved), "url", " https://b.example/hook ");
  assert.deepEqual(webhookOf(draft), { settings: saved.settings, secrets: { url: "https://b.example/hook" }, keepSecrets: ["previous_secret", "secret"] });
  assert.deepEqual(withSecret(draft, "url", ""), webhookDraft(saved));
});

test("what a receiver would refuse is told", () => {
  const draft = webhookDraft(saved);
  assert.deepEqual(risks(withSecret(draft, "secret", signingSecret()), saved), ["newSecret"]);
  assert.deepEqual(risks(withSecret(withSecret(draft, "secret", signingSecret()), "previous_secret", signingSecret()), saved), []);
  assert.deepEqual(risks(keeping(draft, "previous_secret", false), saved), ["previousGone"]);
  assert.deepEqual(keeping(keeping(draft, "previous_secret", false), "previous_secret", true), draft);
  assert.deepEqual(risks(withSecret(webhookDraft(none), "secret", signingSecret()), none), []);
});

test("secrets that murmur cannot open have to be given anew", () => {
  const broken = { ...saved, problem: "The secrets cannot be opened with the keys of [secrets] in murmur's configuration. Enter them again." };
  const draft = webhookDraft(broken);
  assert.deepEqual(webhookOf(draft).keepSecrets, []);
  assert.deepEqual(mistakes(draft), { url: "required", secret: "required" });
});

test("what cannot be right is said beside the field", () => {
  const draft = webhookDraft(none);
  assert.deepEqual(mistakes(draft), { url: "required", secret: "required" });
  const typed = withSecret(withSecret(withSecret(draft, "url", "api.example.com"), "secret", "whsec_c2hvcnQ="), "previous_secret", "not base64!");
  assert.deepEqual(mistakes({ ...typed, events: "" }), { url: "url", secret: "signing", previous_secret: "signing", events: "pick" });
  assert.deepEqual(mistakes(withSecret(withSecret(draft, "url", "https://api.example.com"), "secret", signingSecret())), {});
});

test("events are read by their prefix, and one that is not known stays", () => {
  assert.deepEqual(eventsOf("post.*, report.created"), { on: ["post.created", "post.deleted", "report.created"], other: [] });
  assert.deepEqual(eventsOf("*").on, [...eventTypes]);
  assert.deepEqual(eventsOf(" poll.closed ,"), { on: [], other: ["poll.closed"] });
  assert.equal(withEvents("post.*, poll.closed", ["post.created"]), "post.created, poll.closed");
  assert.equal(withEvents("post.*", []), "");
  assert.equal(webhookDraft(none).events, null);
});
