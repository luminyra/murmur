import { Crumbs } from "@luminyra/console/crumbs";
import { useHost } from "@luminyra/console/embed";
import { useLocation, useParams } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { nav, within } from "@/components/layout/nav";
import { useApp } from "@/hooks/use-apps";
import { short } from "@/lib/format";

// PageCrumbs names the app, the page and, on a page of one thing, what kind of
// thing it is: what somebody wrote does not belong up there. Pages outside an
// app are named by their title alone.
export function PageCrumbs() {
  const { t } = useTranslation();
  const hosted = !!useHost();
  const pathname = useLocation({ select: (l) => l.pathname });
  const { app: id = "", user } = useParams({ strict: false });
  const app = useApp(id);
  if (!id) return null;
  const outer = hosted ? [] : [{ label: app.name, wide: true }];
  if (user) return <Crumbs items={[...outer, { label: t("users.one") }, { label: short(user) }]} />;
  const page = nav(id)[0].items.find((i) => within(pathname, i));
  if (!page) return null;
  const here = { label: t(`nav.pages.${page.label}`), to: page.path };
  if (pathname === page.path) return <Crumbs items={[...outer, here]} />;
  const below = { reports: "cases.one", posts: "subjects.post", settings: "wordList.title" } as const;
  return <Crumbs items={[...outer, here, { label: t(page.label in below ? below[page.label as keyof typeof below] : "subjects.comment") }]} back={here} />;
}
