import { HomeBody, Unserved, useHost } from "@luminyra/console/embed";
import { moreLink, Todo } from "@luminyra/console/overview";
import { useQueries, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Flag } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useSession } from "@/context/session";
import { WaitingCase } from "@/features/overview/waiting";
import { useApps } from "@/hooks/use-apps";
import { count, int } from "@/lib/format";
import { overviewQuery, queueQuery } from "@/lib/queries";

// How many things that wait are named one by one.
const most = 3;

// Home is murmur on the first page of a unified console: the open cases, what
// was written today, and what has waited longest. For every app at once it is
// how much waits in each, as a queue is one app's.
export function Home() {
  const { t } = useTranslation();
  const { me } = useSession();
  const picked = useHost()?.app ?? "";
  const known = useApps();
  const served = !picked || me.apps.some((a) => a.appId === picked);
  const apps = known.filter((a) => !picked || a.appId === picked);
  const asked = useQueries({ queries: apps.map((a) => overviewQuery(a.appId)) });
  const waits = useQuery({ ...queueQuery(picked), enabled: !!picked && served });
  if (!served) return <Unserved />;
  const all = asked.flatMap((q) => q.data ?? []);
  const loading = all.length < asked.length || (!!picked && waits.isPending);
  const open = all.reduce((n, o) => n + int(o.openCaseCount), 0);
  // The last day is today, in UTC.
  const today = (key: "postCount" | "commentCount") => count(all.reduce((n, o) => n + int(o.days.at(-1)?.[key]), 0));
  const busy = apps.map((app, i) => ({ app, open: int(asked[i].data?.openCaseCount), reports: int(asked[i].data?.openReportCount) })).filter((x) => x.open > 0).sort((a, b) => b.open - a.open);
  const cases = waits.data?.cases ?? [];
  return (
    <HomeBody
      loading={loading}
      error={asked.find((q) => q.error && !q.data)?.error ?? (waits.data ? null : waits.error)}
      figures={[
        { label: t("overview.open"), value: count(open), tone: open ? "bad" : undefined },
        { label: t("embedded.postsToday"), value: today("postCount") },
        { label: t("embedded.commentsToday"), value: today("commentCount") },
      ]}
      count={picked ? cases.length : busy.length}
      done={t("cases.allDone")}
    >
      {picked
        ? cases.slice(0, most).map((c) => <WaitingCase key={c.id} app={picked} of={c} />)
        : busy.slice(0, most).map((x) => (
            <Todo key={x.app.appId} icon={<Flag />} title={t("embedded.waitsIn", { app: x.app.name, count: x.open })} action={<Link to="/apps/$app/reports" params={{ app: x.app.appId }} aria-label={t("embedded.toQueue", { app: x.app.name })} className={moreLink}>{t("cases.look")}</Link>}>
              {t("overview.openNote", { count: x.reports })}
            </Todo>
          ))}
    </HomeBody>
  );
}
