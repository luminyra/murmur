import assert from "node:assert/strict";
import { test } from "node:test";

import { int, short, upTo } from "./format.ts";

test("a count at murmur's limit says that there may be more", () => {
  assert.equal(upTo("9999"), (9999).toLocaleString());
  assert.equal(upTo("10000"), `${(10_000).toLocaleString()}+`);
  assert.equal(int(undefined), 0);
});

test("a long ID keeps its ends", () => {
  assert.equal(short("01a2a202-8db2-72e1-b280-002527dc3780"), "01a2a202…dc3780");
  assert.equal(short("official"), "official");
});
