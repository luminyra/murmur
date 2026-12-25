import { type QueryClient, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { useMayChange } from "@/context/session";
import type { Case, Comment, Post, Visibility } from "@/lib/api";
import { audienceOf, caseQuery, commentQuery, postQuery } from "@/lib/queries";
import { qk } from "@/lib/query-keys";

type Thing = Post | Comment | Case;

export interface Opened<T> {
  // data is the thing as it was opened, or as a list had it.
  data?: T;
  // shut says that it, or all of it but what a list shows, has to be opened,
  // which murmur records if it is not for everyone.
  shut: boolean;
  // told says that it is known not to be for everyone.
  told: boolean;
  open: () => void;
  opening: boolean;
  error: Error | null;
}

// useOpened reads one thing for its page. What is for everyone, and all that a
// viewer may see, is read at once. For an admin anything else waits until they
// say so, as murmur keeps a record of who opened what. murmur has no answer
// that says beforehand for whom a thing is: what was read of it or around it
// knows, and a link from elsewhere does not.
function useOpened<T extends Thing>(options: ReturnType<typeof postQuery | typeof commentQuery | typeof caseQuery>, app: string, id: string): Opened<T> {
  const admin = useMayChange();
  const client = useQueryClient();
  const [{ listed, sight }] = useState(() => lookAround(client, app, id));
  const had = client.getQueryData<Thing>(options.queryKey as readonly unknown[]);
  const seenBy = had ? audienceOf(had).visibility : sight;
  const auto = !admin || seenBy === "VISIBILITY_EVERYONE";
  const q = useQuery({ ...(options as ReturnType<typeof postQuery>), enabled: auto });
  const data = (q.data ?? listed) as T | undefined;
  return {
    data,
    shut: !auto && (!data || data.withheld === "WITHHELD_UNTIL_OPENED"),
    told: !!seenBy,
    open: () =>
      void q.refetch().then(() => {
        void client.invalidateQueries({ queryKey: qk.history(app, id) });
        void client.invalidateQueries({ queryKey: ["audit"] });
      }),
    opening: q.isFetching,
    error: q.error,
  };
}

export const useOpenedPost = (app: string, id: string) => useOpened<Post>(postQuery(app, id), app, id);
export const useOpenedComment = (app: string, id: string) => useOpened<Comment>(commentQuery(app, id), app, id);
export const useOpenedCase = (app: string, id: string) => useOpened<Case>(caseQuery(app, id), app, id);

// lookAround goes through what was read of the app, the lists and what was
// opened, for a thing as a list had it, and for whom it is. A comment is for
// those of its post, and so is a case.
function lookAround(client: QueryClient, app: string, id: string): { listed?: Thing; sight?: Visibility } {
  const read = new Set(["posts", "comments", "post-comments", "cases", "queue", "activity", "down-of", "case", "comment"]);
  const found: { listed?: Thing; sight?: Visibility } = {};
  const look = (v: unknown) => {
    if (!v || typeof v !== "object") return;
    if (Array.isArray(v)) return v.forEach(look);
    const x = v as Partial<Case> & Record<string, unknown>;
    if (!x.withheld) return [x.pages, x.items, x.posts, x.comments, x.cases].forEach(look);
    if (x.id === id) found.listed ??= x as Thing;
    if (x.id === id || x.postId === id || x.commentId === id) found.sight ??= audienceOf(x as Thing).visibility;
  };
  for (const [, data] of client.getQueriesData({ predicate: ({ queryKey: [name, of] }) => read.has(String(name)) && of === app })) look(data);
  return found;
}
