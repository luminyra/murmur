import assert from "node:assert/strict";
import { test } from "node:test";

import { span } from "./days.ts";

test("a range of days ends with the midnight after its last", () => {
  assert.deepEqual(span("2026-12-31", "2026-12-31"), { since: new Date(2026, 11, 31).toISOString(), until: new Date(2027, 0, 1).toISOString() });
});

test("a day that is none is no bound", () => {
  assert.deepEqual(span(undefined, "yesterday"), { since: undefined, until: undefined });
});
