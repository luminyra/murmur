import { type InfiniteData, useQueryClient } from "@tanstack/react-query";

import { useSession } from "@/context/session";
import { closed, down, settled } from "@/lib/after";
import { api, type Case, type Comment, pathOf, type Post, type Resolution, type Settlement } from "@/lib/api";
import { int } from "@/lib/format";
import { qk } from "@/lib/query-keys";

type Comments = InfiniteData<{ items: Comment[]; next?: string }>;

// useChanges is what an admin does: take a post or a comment down, and settle a
// case. The lists are read again after it (lib/query of @luminyra/console);
// what was opened is not, and is brought up to date here.
export function useChanges(app: string) {
  const client = useQueryClient();
  const { me } = useSession();
  // told changes what the open pages have of a post, a comment or a case.
  const told = <T>(key: readonly unknown[], change: (was: T) => T) => client.setQueryData<T>(key, (was) => was && change(was));
  const oneLess = (post: string) => told<Post>(qk.post(app, post), (p) => ({ ...p, commentCount: String(Math.max(0, int(p.commentCount) - 1)) }));
  const inComments = (post: string, id: string, change: (was: Comment) => Comment) => told<Comments>(qk.postComments(app, post), (l) => ({ ...l, pages: l.pages.map((p) => ({ ...p, items: p.items.map((c) => (c.id === id ? change(c) : c)) })) }));

  // forget drops what was opened of the comments of a post, which are gone with
  // it.
  const forget = (post: string) => client.removeQueries({ type: "inactive", predicate: ({ queryKey: [name, of], state }) => name === "comment" && of === app && (state.data as Comment | undefined)?.postId === post });

  const takeDown = async (x: Post | Comment, reason: string) => {
    const comment = "postId" in x;
    const now = await api.post<Post | Comment>(pathOf(app, [comment ? "comments" : "posts", x.id], "takeDown"), { reason });
    client.setQueryData(comment ? qk.comment(app, x.id) : qk.post(app, x.id), now);
    if (comment) {
      inComments(x.postId, x.id, () => now as Comment);
      oneLess(x.postId);
    } else forget(x.id);
    const s: Settlement = { resolution: "RESOLUTION_TAKEN_DOWN", time: now.deletion?.time ?? new Date().toISOString(), actor: "ACTOR_OPERATOR", actorId: me.id, reason };
    if (x.openCaseId) told<Case>(qk.case(app, x.openCaseId), (c) => closed(c, s));
  };

  const settle = async (c: Case, resolution: Resolution, reason: string) => {
    const now = await api.post<Case>(pathOf(app, ["cases", c.id], "settle"), { resolution, reason });
    client.setQueryData<Case>(qk.case(app, c.id), (was) => settled(now, was));
    const s = now.settlement;
    if (!s) return;
    const change = <T extends Post | Comment>(x: T): T => (s.resolution === "RESOLUTION_TAKEN_DOWN" ? down(x, s) : { ...x, openCaseId: "", openReportCount: "0" });
    if (!c.commentId) {
      if (s.resolution === "RESOLUTION_TAKEN_DOWN") forget(c.postId);
      return void told<Post>(qk.post(app, c.postId), change);
    }
    told<Comment>(qk.comment(app, c.commentId), change);
    inComments(c.postId, c.commentId, change);
    if (s.resolution === "RESOLUTION_TAKEN_DOWN" && c.subjectState === "STATE_LIVE") oneLess(c.postId);
  };
  return { takeDown, settle };
}
