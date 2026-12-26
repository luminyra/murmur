import type { RouterPlace } from "@luminyra/console/embed";
import { record, scrolls, withRecords } from "@luminyra/console/records";
import { NotFound } from "@luminyra/console/not-found";
import type { QueryClient } from "@tanstack/react-query";
import { type AnyRouter, createRootRouteWithContext, createRoute, createRouter, lazyRouteComponent } from "@tanstack/react-router";
import { z } from "zod";

import { AuthenticatedLayout } from "@/components/layout/authenticated-layout";
import type { Session } from "@/context/session";

interface RouterContext {
  session: Session;
  queryClient: QueryClient;
}

// Routes live in the URL's hash, so any static host serves one file for
// every page and a reload never reaches the API's paths. Each page is its
// own chunk, loaded when the page is first opened.
const root = createRootRouteWithContext<RouterContext>()({ component: AuthenticatedLayout, notFoundComponent: NotFound });
const getParentRoute = () => root;

// The filters of a list are in its address. One that makes no sense, as in
// a link typed by hand, is left out.
const text = z.coerce.string().optional().catch(undefined);
const day = z.iso.date().optional().catch(undefined);
// Without a state, a list is of what is there.
const written = z.object({ author: text, audience: text, state: z.enum(["deleted", "down"]).optional().catch(undefined), from: day, to: day });

const overview = createRoute({ getParentRoute, path: "/apps/$app", component: withRecords(lazyRouteComponent(() => import("@/features/overview"), "OverviewPage")) });

const reports = createRoute({
  getParentRoute,
  path: "/apps/$app/reports",
  validateSearch: z.object({ state: z.enum(["settled"]).optional().catch(undefined), author: text }),
  component: withRecords(lazyRouteComponent(() => import("@/features/reports"), "Reports")),
});

const posts = createRoute({ getParentRoute, path: "/apps/$app/posts", validateSearch: written, component: withRecords(lazyRouteComponent(() => import("@/features/posts"), "Posts")) });

const comments = createRoute({ getParentRoute, path: "/apps/$app/comments", validateSearch: written, component: withRecords(lazyRouteComponent(() => import("@/features/comments"), "Comments")) });

const settings = createRoute({ getParentRoute, path: "/apps/$app/settings", component: withRecords(lazyRouteComponent(() => import("@/features/app-settings"), "AppSettingsPage")) });

const routeTree = root.addChildren([
  createRoute({ getParentRoute, path: "/", component: lazyRouteComponent(() => import("@/features/overview/start"), "Start") }),
  overview.addChildren([
    createRoute({ getParentRoute: () => overview, path: "users/$user", ...record(lazyRouteComponent(() => import("@/features/users/user-detail"), "UserDetail")) }),
  ]),
  reports.addChildren([
    createRoute({ getParentRoute: () => reports, path: "$case", ...record(lazyRouteComponent(() => import("@/features/reports/case-detail"), "CaseDetail")) }),
  ]),
  posts.addChildren([
    createRoute({ getParentRoute: () => posts, path: "$post", ...record(lazyRouteComponent(() => import("@/features/posts/post-detail"), "PostDetail")) }),
  ]),
  comments.addChildren([
    createRoute({ getParentRoute: () => comments, path: "$comment", ...record(lazyRouteComponent(() => import("@/features/comments/comment-detail"), "CommentDetail")) }),
  ]),
  settings.addChildren([
    createRoute({ getParentRoute: () => settings, path: "words", ...record(lazyRouteComponent(() => import("@/features/app-settings/words"), "WordListPage")) }),
  ]),
  createRoute({
    getParentRoute,
    path: "/audit",
    validateSearch: z.object({ app: text, operator: text, action: text, resource: text, from: day, to: day }),
    component: lazyRouteComponent(() => import("@/features/audit"), "Audit"),
  }),
]);

// makeRouter makes the router of these pages, for a history and the part of the
// address before them.
export const makeRouter = (at: RouterPlace) => {
  const router = createRouter({
    routeTree,
    ...at,
    // Whoever renders the router passes the session and query client.
    context: { session: undefined!, queryClient: undefined! },
    defaultPreload: "intent",
    scrollRestoration: scrolls((): AnyRouter => router),
  });
  return router;
};

export type Router = ReturnType<typeof makeRouter>;

declare module "@tanstack/react-router" {
  interface Register {
    router: Router;
  }
}
