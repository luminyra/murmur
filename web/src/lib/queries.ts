import type { Cursor } from "@luminyra/console/data-table/data-table";
import { readPart } from "@luminyra/console/lib/pages";
import { infiniteQueryOptions, queryOptions, useInfiniteQuery } from "@tanstack/react-query";

import { api, type AppKey, type AppSettings, type AuditEvent, type Case, type Comment, type Overview, pathOf, type Post, type Query, type Report, type UserActivity, type Visibility, type WebhookSettings, type WordList } from "@/lib/api";
import { qk } from "@/lib/query-keys";
import { queue, queueSize } from "@/lib/queue";

// How many rows a page of a table has, which is one page of the API.
export const pageSize = 25;

// murmur records each time an admin reads what is not for everyone. once is
// for such an answer: it is kept as it is, and asked for again by nobody but
// the operator.
// A viewer's are not recorded, as they get nothing of it.
const once = (recorded: boolean) => (recorded ? ("static" as const) : 10_000);

// murmur's lists come in pages, each with the token of the next. With several
// filters a page may be short or empty and go on.
function pages<T>(key: readonly unknown[], path: string, name: string, query: Query = {}, recorded = false) {
  return infiniteQueryOptions({
    queryKey: key,
    queryFn: ({ pageParam }) =>
      readPart<T>(async (token) => {
        const r = await api.get<Record<string, unknown>>(path, { page_size: pageSize, ...query, page_token: token });
        return { items: (r[name] ?? []) as T[], next: String(r.nextPageToken ?? "") };
      }, pageParam),
    initialPageParam: "",
    getNextPageParam: (last) => last.next || undefined,
    staleTime: once(recorded),
  });
}

// usePages reads such a list as a table's cursor, once it is enabled.
export function usePages<T>(options: ReturnType<typeof pages<T>>, enabled = true): { cursor: Cursor<T>; error: Error | null; loading: boolean } {
  const q = useInfiniteQuery({ ...options, enabled });
  return {
    cursor: { pages: q.data?.pages.map((p) => p.items) ?? [], hasMore: q.hasNextPage, loading: q.isFetching, load: () => q.fetchNextPage() },
    error: q.error,
    loading: q.isPending,
  };
}

export const appSettingsQuery = (app: string) => queryOptions({ queryKey: qk.appSettings(app), queryFn: () => api.get<AppSettings>(pathOf(app, [])) });
export const appKeysQuery = (app: string) => queryOptions({ queryKey: qk.appKeys(app), queryFn: () => api.get<{ keys: AppKey[] }>(pathOf(app, ["keys"])).then((r) => r.keys) });
export const webhookQuery = (app: string) => queryOptions({ queryKey: qk.webhook(app), queryFn: () => api.get<WebhookSettings>(pathOf(app, ["webhook"])) });
// A word list may have 1 MB, which is not read again each time that somebody
// looks at the window. A save of an old one is refused.
export const wordListQuery = (app: string) => queryOptions({ queryKey: qk.wordList(app), queryFn: () => api.get<WordList>(pathOf(app, ["wordList"])), staleTime: 60_000, refetchOnWindowFocus: false });

export const overviewQuery = (app: string) => queryOptions({ queryKey: qk.overview(app), queryFn: () => api.get<Overview>(pathOf(app, ["overview"])), staleTime: 30_000 });
export const queueQuery = (app: string) =>
  queryOptions({ queryKey: qk.queue(app), queryFn: () => api.get<{ cases: Case[]; nextPageToken: string }>(pathOf(app, ["cases"]), { page_size: queueSize }).then((r) => queue(r.cases, !!r.nextPageToken)) });

export const casesQuery = (app: string, filter: Record<string, string | undefined>) => pages<Case>(qk.cases(app, filter), pathOf(app, ["cases"]), "cases", filter);
export const caseReportsQuery = (app: string, id: string, recorded: boolean) => pages<Report>(qk.caseReports(app, id), pathOf(app, ["cases", id, "reports"]), "reports", {}, recorded);
export const postsQuery = (app: string, filter: Record<string, string | undefined>) => pages<Post>(qk.posts(app, filter), pathOf(app, ["posts"]), "posts", filter);
export const postCommentsQuery = (app: string, id: string, recorded: boolean) => pages<Comment>(qk.postComments(app, id), pathOf(app, ["posts", id, "comments"]), "comments", {}, recorded);
export const commentsQuery = (app: string, filter: Record<string, string | undefined>) => pages<Comment>(qk.comments(app, filter), pathOf(app, ["comments"]), "comments", filter);

// audienceOf is who sees a post, or what a comment or a case is about.
export const audienceOf = (x: Post | Comment | Case): { visibility: Visibility; audiences: string[] } => ("content" in x ? x.content : x);
export const forEveryone = (x: Post | Comment | Case) => audienceOf(x).visibility === "VISIBILITY_EVERYONE";

// One thing as a whole. Opening it is recorded unless it is for everyone.
function opened<T extends Post | Comment | Case>(queryKey: readonly unknown[], path: string) {
  return queryOptions({ queryKey, queryFn: () => api.get<T>(path), staleTime: ({ state: { data } }) => once(!!data && !forEveryone(data) && data.withheld !== "WITHHELD_NEEDS_ADMIN") });
}
export const postQuery = (app: string, id: string) => opened<Post>(qk.post(app, id), pathOf(app, ["posts", id]));
export const commentQuery = (app: string, id: string) => opened<Comment>(qk.comment(app, id), pathOf(app, ["comments", id]));
export const caseQuery = (app: string, id: string) => opened<Case>(qk.case(app, id), pathOf(app, ["cases", id]));

export const activityQuery = (app: string, user: string) => queryOptions({ queryKey: qk.activity(app, user), queryFn: () => api.get<UserActivity>(pathOf(app, ["users", user, "activity"])) });
// Their reports with every note, which is recorded when one is about something
// that is not for everyone. No answer says beforehand whether one is.
export const userReportsQuery = (app: string, user: string) => pages<Report>(qk.userReports(app, user), pathOf(app, ["users", user, "reports"]), "reports", {}, true);

// The newest few that were taken down of one user.
const few = 5;
export const downOfQuery = (app: string, user: string) =>
  queryOptions({
    queryKey: qk.downOf(app, user),
    queryFn: async () => {
      const filter = { author: user, state: "STATE_TAKEN_DOWN", page_size: few };
      const [{ posts }, { comments }] = await Promise.all([api.get<{ posts: Post[] }>(pathOf(app, ["posts"]), filter), api.get<{ comments: Comment[] }>(pathOf(app, ["comments"]), filter)]);
      return [...posts, ...comments].sort((a, b) => Date.parse(b.deletion?.time ?? "") - Date.parse(a.deletion?.time ?? "")).slice(0, few);
    },
  });

export const auditQuery = (filter: Record<string, string | undefined>) => pages<AuditEvent>(qk.audit(filter), "audit", "events", filter);
export const historyQuery = (app: string, id: string) =>
  queryOptions({ queryKey: qk.history(app, id), queryFn: () => api.get<{ events: AuditEvent[]; nextPageToken: string }>("audit", { app_id: app, resource_id: id, page_size: few }).then((r) => ({ events: r.events, more: !!r.nextPageToken })) });
