import assert from "node:assert/strict";
import { test } from "node:test";

import { duration, int, inUnits, short, size, upTo } from "./format.ts";

test("a count at murmur's limit says that there may be more", () => {
  assert.equal(upTo("9999"), (9999).toLocaleString());
  assert.equal(upTo("10000"), `${(10_000).toLocaleString()}+`);
  assert.equal(int(undefined), 0);
});

test("a long ID keeps its ends", () => {
  assert.equal(short("01a2a202-8db2-72e1-b280-002527dc3780"), "01a2a202…dc3780");
  assert.equal(short("official"), "official");
});

test("times and sizes are in words", () => {
  assert.deepEqual([inUnits(3600), inUnits(90), inUnits(172_800)], [{ count: 1, unit: "hour" }, { count: 90, unit: "second" }, { count: 2, unit: "day" }]);
  assert.deepEqual([duration(3600), duration(600)], ["1 hour", "10 minutes"]);
  assert.deepEqual([size(1), size(1536), size(1 << 20)], ["1 byte", "1.5 kB", "1 MB"]);
});
