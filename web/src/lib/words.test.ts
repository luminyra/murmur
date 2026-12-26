import assert from "node:assert/strict";
import { test } from "node:test";

import { find, lineAt, lineOf, placeOf, tally, typedLines } from "./words.ts";

const list = "# ads\n[ads]\nfirst\n  second word \n\n字\tspam\n[ allow ]\nfirstborn\n[abuse]\nthird";

test("words are counted, and notes, headings and exceptions are not among them", () => {
  assert.deepEqual(tally(list), { words: 4, allowed: 1, bytes: new TextEncoder().encode(list).length });
  assert.deepEqual(tally(""), { words: 0, allowed: 0, bytes: 0 });
  assert.equal(tally("# note\n\n  \n[ads]").words, 0);
});

test("a list of 1 MB is counted at once", () => {
  const long = Array.from({ length: 120_000 }, (_, i) => `w${i.toString(36)}`).join("\n");
  const from = performance.now();
  assert.equal(tally(long).words, 120_000);
  assert.ok(performance.now() - from < 500);
});

test("a line is found by its number, and a place has one", () => {
  assert.deepEqual(placeOf("ab\ncd\n\nef", 1), [0, 2]);
  assert.deepEqual(placeOf("ab\ncd\n\nef", 2), [3, 5]);
  assert.deepEqual(placeOf("ab\ncd\n\nef", 3), [6, 6]);
  assert.deepEqual(placeOf("ab\ncd\n\nef", 4), [7, 9]);
  assert.deepEqual([0, 2, 3, 6, 7, 9].map((at) => lineAt("ab\ncd\n\nef", at)), [1, 1, 2, 3, 4, 4]);
  assert.deepEqual([lineOf(list, "second word"), lineOf(list, "字"), lineOf(list, "none")], [4, 6, 0]);
});

test("a search goes on after the last place, and begins again at the end", () => {
  const text = "Cat\ndog\ncat (x)";
  assert.equal(find(text, "cat", 0), 0);
  assert.equal(find(text, "cat", 3), 8);
  assert.equal(find(text, "cat", 11), 0);
  assert.equal(find(text, "(x)", 0), 12);
  assert.equal(find(text, "bird", 5), -1);
});

test("a text field has one kind of line end", () => {
  assert.equal(typedLines("a\r\nb\rc\n"), "a\nb\nc\n");
});
