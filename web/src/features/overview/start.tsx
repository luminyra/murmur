import { AppMark } from "@luminyra/console/app-mark";
import { EmptyState } from "@luminyra/console/empty-state";
import { PageHeader } from "@luminyra/console/page-header";
import { List, ListItem, Section } from "@luminyra/console/section";
import { useQueries } from "@tanstack/react-query";
import { Link, Navigate } from "@tanstack/react-router";
import { ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useSession } from "@/context/session";
import { AddAppButton } from "@/features/app-settings/add-app";
import { markOf, useApps } from "@/hooks/use-apps";
import { useCurrentApp } from "@/hooks/use-current-app";
import { int } from "@/lib/format";
import { overviewQuery } from "@/lib/queries";

// Start leads to the app looked at last. In a unified console that is at every
// app one is chosen first, as each page is of one.
export function Start() {
  const { t } = useTranslation();
  const { me } = useSession();
  const apps = useApps();
  const current = useCurrentApp();
  const asked = useQueries({ queries: apps.map((a) => ({ ...overviewQuery(a.appId), enabled: !current })) });
  if (current) return <Navigate to="/apps/$app" params={{ app: current.appId }} replace />;
  return (
    <>
      <PageHeader title={t("nav.pages.overview")} description={t("start.description")} />
      <Section flush title={t(apps.length ? "start.pick" : "start.noneTitle")} action={apps.length > 0 && me.settings && <AddAppButton size="sm" variant="ghost" />}>
        {!apps.length ? (
          <div className="flex flex-col items-center pb-10">
            <EmptyState className="pb-5">{t(me.settings ? "start.none" : "start.noneReader")}</EmptyState>
            <AddAppButton />
          </div>
        ) : (
          <List>
            {apps.map((a, i) => (
              <ListItem key={a.appId} className="relative min-h-15 hover:bg-muted/50">
                <span className="flex min-w-0 items-center gap-3">
                  <AppMark {...markOf(a)} size="sm" beside />
                  <span className="flex min-w-0 flex-col leading-snug">
                    <Link to="/apps/$app" params={{ app: a.appId }} className="truncate rounded-sm font-medium outline-ring after:absolute after:inset-0 focus-visible:outline-2">
                      {a.name}
                    </Link>
                    {asked[i]?.data && <span className="text-xs text-muted-foreground">{int(asked[i].data.openCaseCount) ? t("cases.waiting", { count: int(asked[i].data.openCaseCount) }) : t("cases.noneWaiting")}</span>}
                  </span>
                </span>
                <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
              </ListItem>
            ))}
          </List>
        )}
      </Section>
    </>
  );
}
