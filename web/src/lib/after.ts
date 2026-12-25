import type { Case, Comment, Post, PostContent, Settlement } from "./api";

// What an operator opened is kept, not read again, since each reading is
// recorded. These say what a change made of it.

const bare = (c: PostContent): PostContent => ({ ...c, text: "", tags: [], place: "", attributes: {}, attachments: c.attachments.map((a) => ({ ...a, key: "" })), refs: c.refs.map((r) => ({ ...r, title: "" })) });

// down is a post or a comment that the settlement of its case took down. One
// that was deleted before stays as it was.
export function down<T extends Post | Comment>(was: T, s: Settlement): T {
  const closed = { ...was, openCaseId: "", openReportCount: "0" };
  if (was.state !== "STATE_LIVE") return closed;
  const gone = { ...closed, state: "STATE_TAKEN_DOWN" as const, withheld: "WITHHELD_DELETED" as const, textCut: false, deletion: { time: s.time, actor: s.actor, reason: s.reason } };
  return "content" in gone ? { ...gone, content: bare(gone.content) } : { ...gone, text: "" };
}

// settled is the case as murmur answers its settling, with the content that was
// opened before, which that answer leaves out.
export const settled = (now: Case, was: Case | undefined): Case => (was?.withheld === "WITHHELD_UNSPECIFIED" ? { ...now, content: was.content, withheld: was.withheld, textCut: was.textCut } : now);

// closed is a case whose post or comment was taken down on a page of its own.
export const closed = (was: Case, s: Settlement): Case => ({ ...was, subjectState: "STATE_TAKEN_DOWN", settlement: s });
