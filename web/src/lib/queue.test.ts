import assert from "node:assert/strict";
import { test } from "node:test";

import type { Case } from "./api";
import { queue } from "./queue.ts";

test("the case that has waited longest comes first, whatever was reported last", () => {
  const of = (id: string, firstReportTime: string) => ({ id, firstReportTime }) as Case;
  // As text, the time without a fraction would come last.
  const q = queue([of("b", "2026-12-02T00:00:00.5Z"), of("a", "2026-12-02T00:00:00Z"), of("c", "2026-12-03T00:00:00Z")], true);
  assert.deepEqual(q.cases.map((c) => c.id), ["a", "b", "c"]);
  assert.equal(q.whole, false);
});
