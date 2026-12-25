import assert from "node:assert/strict";
import { test } from "node:test";

import { kindOfId } from "./id.ts";

test("an ID says what it is of, and a word is none", () => {
  assert.equal(kindOfId("pst_6pjzmted7kevt5xw3mxlxmgpas"), "post");
  assert.equal(kindOfId("cmt_xfuio5c4lwmyx34uosdlt5iyda"), "comment");
  assert.equal(kindOfId("cas_vu44denksmcpk744cx2y4avrzi"), "case");
  assert.equal(kindOfId("01a2a202-8db2-72e1-b280-002527dc3780"), "user");
  for (const word of ["", "comments", "audit log", "举报", "x".repeat(129)]) assert.equal(kindOfId(word), undefined, word);
});
