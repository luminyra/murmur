import assert from "node:assert/strict";
import { test } from "node:test";

import { down, settled } from "./after.ts";
import type { Case, Comment, Post, Settlement } from "./api";

const by: Settlement = { resolution: "RESOLUTION_TAKEN_DOWN", time: "2026-12-26T00:00:00Z", actor: "ACTOR_OPERATOR", actorId: "u", reason: "rule 3" };
const content = { text: "secret", tags: ["x"], place: "here", attributes: { k: "v" }, attachments: [{ key: "a/1", contentType: "image/webp" }], refs: [{ kind: "book", id: "7", title: "T" }], visibility: "VISIBILITY_AUDIENCES", audiences: ["team"] };

test("nothing that anyone wrote is left of what was taken down", () => {
  const p = down({ id: "p", state: "STATE_LIVE", content, openCaseId: "c", openReportCount: "2" } as unknown as Post, by);
  assert.equal(p.state, "STATE_TAKEN_DOWN");
  assert.equal(p.openCaseId, "");
  assert.deepEqual(p.content, { ...content, text: "", tags: [], place: "", attributes: {}, attachments: [{ key: "", contentType: "image/webp" }], refs: [{ kind: "book", id: "7", title: "" }] });
  assert.equal(down({ id: "c", state: "STATE_LIVE", text: "secret" } as unknown as Comment, by).text, "");
});

test("what its author deleted before was not taken down", () => {
  assert.equal(down({ id: "p", state: "STATE_DELETED", content } as unknown as Post, by).state, "STATE_DELETED");
});

test("a settled case keeps the content that was opened", () => {
  const now = { id: "c", withheld: "WITHHELD_UNTIL_OPENED", content: { text: "" }, settlement: by } as unknown as Case;
  const was = { id: "c", withheld: "WITHHELD_UNSPECIFIED", content: { text: "secret" }, settlement: null } as unknown as Case;
  assert.equal(settled(now, was).content.text, "secret");
  assert.equal(settled(now, was).settlement, by);
  assert.equal(settled(now, undefined), now);
});
