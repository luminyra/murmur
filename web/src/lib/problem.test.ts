import assert from "node:assert/strict";
import { test } from "node:test";

import { problem } from "./problem.ts";

test("a refusal of murmur's has its reason and its words", () => {
  assert.deepEqual(problem('{"type":"https://murmur.luminyra.dev/MURMUR_NOT_FOUND","title":"Not Found","detail":"No such file."}'), { message: "No such file.", reason: "MURMUR_NOT_FOUND" });
  assert.deepEqual(problem('{"message":"The key is not one of a file.","details":[{"reason":"MURMUR_INVALID_ARGUMENT"}]}'), { message: "The key is not one of a file.", reason: "MURMUR_INVALID_ARGUMENT" });
});

test("what a proxy answers is kept as it is", () => {
  assert.deepEqual(problem(" 502 Bad Gateway\n"), { message: "502 Bad Gateway", reason: "" });
});
