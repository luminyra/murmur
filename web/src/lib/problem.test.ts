import assert from "node:assert/strict";
import { test } from "node:test";

import { problem, told } from "./problem.ts";

test("a refusal of murmur's has its reason and its words", () => {
  assert.deepEqual(problem('{"type":"https://murmur.luminyra.dev/MURMUR_NOT_FOUND","title":"Not Found","detail":"No such file."}'), { message: "No such file.", reason: "MURMUR_NOT_FOUND" });
  assert.deepEqual(problem('{"message":"The key is not one of a file.","details":[{"reason":"MURMUR_INVALID_ARGUMENT"}]}'), { message: "The key is not one of a file.", reason: "MURMUR_INVALID_ARGUMENT" });
});

test("what a proxy answers is kept as it is", () => {
  assert.deepEqual(problem(" 502 Bad Gateway\n"), { message: "502 Bad Gateway", reason: "" });
});

test("what murmur says of something entered is known by its field", () => {
  assert.deepEqual(told("app_id: is of no app that ward has"), { field: "app_id", key: "noSuchApp" });
  assert.deepEqual(told("key: is not one that ward takes as a secret key of the app"), { field: "key", key: "wardKeyOther" });
  assert.deepEqual(told("url: is an address in an internal network, which murmur does not call unless webhooks.allow_networks in its configuration lists it"), { field: "url", key: "internalAddress" });
  assert.deepEqual(told("limits.posts: max must not be negative"), { field: "limits.posts", key: "limits" });
  assert.deepEqual(told("secret: The stored secrets cannot be opened any more. Enter them again."), { field: "secret", key: "secretAgain" });
  assert.deepEqual(told("secret: There is no stored secret of that name. Enter it."), { field: "secret", key: "secretAgain" });
  assert.deepEqual(told("reason: is required"), { field: "reason", key: undefined });
  assert.deepEqual(told("Something else"), { field: "", key: undefined });
});

test("the line of a word list that is wrong is read", () => {
  assert.deepEqual(told("words: syntax error: line 1203: section header without ]"), { field: "words", key: "lineHeading", line: 1203 });
  assert.deepEqual(told("words: syntax error: line 2: allowed word with a category"), { field: "words", key: "lineAllowed", line: 2 });
  assert.deepEqual(told("words: syntax error: line 7: something new"), { field: "words", key: "line", line: 7 });
  assert.deepEqual(told('words: word is empty after normalization: "\\"--\\""'), { field: "words", key: "wordsEmpty", word: '"--"' });
  assert.deepEqual(told("words: must have a word when the filter is on"), { field: "words", key: "wordsNone" });
});
