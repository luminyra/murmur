import type { RouterPlace } from "@luminyra/console/embed";
import { NotFound } from "@luminyra/console/not-found";
import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, createRoute, createRouter, lazyRouteComponent } from "@tanstack/react-router";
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

const routeTree = root.addChildren([
  createRoute({ getParentRoute, path: "/", component: lazyRouteComponent(() => import("@/features/overview/start"), "Start") }),
  createRoute({ getParentRoute, path: "/apps/$app", component: lazyRouteComponent(() => import("@/features/overview"), "OverviewPage") }),
  createRoute({
    getParentRoute,
    path: "/apps/$app/reports",
    validateSearch: z.object({ state: z.enum(["settled"]).optional().catch(undefined), author: text }),
    component: lazyRouteComponent(() => import("@/features/reports"), "Reports"),
  }),
  createRoute({ getParentRoute, path: "/apps/$app/reports/$case", component: lazyRouteComponent(() => import("@/features/reports/case-detail"), "CaseDetail") }),
  createRoute({ getParentRoute, path: "/apps/$app/posts", validateSearch: written, component: lazyRouteComponent(() => import("@/features/posts"), "Posts") }),
  createRoute({ getParentRoute, path: "/apps/$app/posts/$post", component: lazyRouteComponent(() => import("@/features/posts/post-detail"), "PostDetail") }),
  createRoute({ getParentRoute, path: "/apps/$app/comments", validateSearch: written, component: lazyRouteComponent(() => import("@/features/comments"), "Comments") }),
  createRoute({ getParentRoute, path: "/apps/$app/comments/$comment", component: lazyRouteComponent(() => import("@/features/comments/comment-detail"), "CommentDetail") }),
  createRoute({ getParentRoute, path: "/apps/$app/users/$user", component: lazyRouteComponent(() => import("@/features/users/user-detail"), "UserDetail") }),
  createRoute({ getParentRoute, path: "/apps/$app/settings", component: lazyRouteComponent(() => import("@/features/app-settings"), "AppSettingsPage") }),
  createRoute({ getParentRoute, path: "/apps/$app/settings/words", component: lazyRouteComponent(() => import("@/features/app-settings/words"), "WordListPage") }),
  createRoute({
    getParentRoute,
    path: "/audit",
    validateSearch: z.object({ app: text, operator: text, action: text, resource: text, from: day, to: day }),
    component: lazyRouteComponent(() => import("@/features/audit"), "Audit"),
  }),
]);

// makeRouter makes the router of these pages, for a history and the part of the
// address before them.
export const makeRouter = (at: RouterPlace) =>
  createRouter({
    routeTree,
    ...at,
    // Whoever renders the router passes the session and query client.
    context: { session: undefined!, queryClient: undefined! },
    defaultPreload: "intent",
    scrollRestoration: true,
  });

export type Router = ReturnType<typeof makeRouter>;

declare module "@tanstack/react-router" {
  interface Register {
    router: Router;
  }
}
