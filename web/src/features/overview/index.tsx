import { Metric } from "@luminyra/console/charts/metric";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { Facts } from "@luminyra/console/facts";
import { moreLink, overviewColumns, Picture, Todos } from "@luminyra/console/overview";
import { PageHeader } from "@luminyra/console/page-header";
import { Figure, Figures, List, ListItem, Section } from "@luminyra/console/section";
import { Skeleton } from "@luminyra/console/ui/skeleton";
import { When } from "@luminyra/console/when";
import { useQuery } from "@tanstack/react-query";
import { getRouteApi, Link } from "@tanstack/react-router";
import { Flag, MessagesSquare, Newspaper } from "lucide-react";
import { lazy, Suspense } from "react";
import { useTranslation } from "react-i18next";

import { SubjectTile } from "@/components/marks";
import { Standing } from "@/components/notices";
import { Operator } from "@/components/operator";
import { useSession } from "@/context/session";
import { useApp } from "@/hooks/use-apps";
import { useWords } from "@/hooks/use-words";
import type { Overview, Takedown } from "@/lib/api";
import { count, int, shortDay, upTo } from "@/lib/format";
import { overviewQuery, queueQuery } from "@/lib/queries";

import { WaitingCase } from "./waiting";

const Daily = lazy(() => import("./daily").then((m) => ({ default: m.Daily })));

const route = getRouteApi("/apps/$app");

// How many of the open cases stand on the overview.
const most = 5;

// OverviewPage answers, for one app: what waits for somebody, how much is
// posted, and what was taken down lately.
export function OverviewPage() {
  const { t } = useTranslation();
  const { app } = route.useParams();
  const q = useQuery(overviewQuery(app));
  const o = q.data;
  return (
    <>
      <PageHeader title={t("nav.pages.overview")} description={t("overview.description")} />
      <Standing app={app} />
      <ErrorAlert error={q.error} className="mb-5" />
      {(o || !q.error) && (
        <>
          <Headline overview={o} />
          <div className={overviewColumns}>
            <div>
              <Queue app={app} />
              <Section title={t("overview.perDay")} description={t("overview.perDayHint")}>
                {o ? <Suspense fallback={<Skeleton className="h-60 w-full" />}><Daily days={o.days} /></Suspense> : <Skeleton className="h-60 w-full" />}
              </Section>
            </div>
            <div>
              <Down app={app} takedowns={o?.takedowns} />
              <Setup app={app} />
            </div>
          </div>
        </>
      )}
    </>
  );
}

const sum = (days: Overview["days"], key: "postCount" | "commentCount") => days.reduce((n, d) => n + int(d[key]), 0);

// Headline is what waits, and what was written in the last week beside the week
// before. The lines are of the whole 30 days.
function Headline({ overview: o }: { overview?: Overview }) {
  const { t } = useTranslation();
  const waiting = int(o?.openCaseCount);
  const written = (key: "postCount" | "commentCount") => {
    const days = o?.days ?? [];
    const now = sum(days.slice(-7), key);
    return {
      value: count(now),
      change: { now, before: sum(days.slice(-14, -7), key), good: "none" as const, days: 7 },
      trend: days.length > 1 ? { values: days.map((d) => int(d[key])), label: (i: number) => `${shortDay(days[i].date)}  ${count(int(days[i][key]))}` } : undefined,
    };
  };
  return (
    <Figures columns={3} className="mb-5">
      <Figure icon={Flag} label={t("overview.open")} loading={!o} value={upTo(o?.openCaseCount)} tone={waiting ? "alert" : undefined} sub={waiting ? t("overview.openNote", { count: int(o?.openReportCount) }) : t("cases.noneWaiting")} />
      <Metric icon={Newspaper} label={t("overview.posts")} loading={!o} {...written("postCount")} />
      <Metric icon={MessagesSquare} label={t("overview.comments")} loading={!o} {...written("commentCount")} />
    </Figures>
  );
}

// Queue is the open cases that have waited longest.
function Queue({ app }: { app: string }) {
  const { t } = useTranslation();
  const q = useQuery(queueQuery(app));
  const cases = q.data?.cases ?? [];
  return (
    <Todos title={t("overview.queue")} count={cases.length} done={t("cases.allDone")} loading={q.isPending} error={q.error} action={cases.length > 0 && <Link to="/apps/$app/reports" params={{ app }} className={moreLink}>{t("overview.allCases")}</Link>}>
      {cases.slice(0, most).map((c) => <WaitingCase key={c.id} app={app} of={c} />)}
      {q.data && !q.data.whole && <li className="px-4 py-3 text-xs text-muted-foreground sm:px-5">{t("overview.notWhole", { count: cases.length })}</li>}
    </Todos>
  );
}

// Down is what was taken down lately, by operators and by the app itself.
function Down({ app, takedowns }: { app: string; takedowns?: Takedown[] }) {
  const { t } = useTranslation();
  return (
    <Section flush title={t("overview.down")} action={!!takedowns?.length && <Link to="/apps/$app/posts" params={{ app }} search={{ state: "down" }} className={moreLink}>{t("overview.allDown")}</Link>}>
      <List loading={!takedowns} empty={takedowns?.length === 0 && t("overview.noDown")}>
        {takedowns?.slice(0, 6).map((x) => (
          <ListItem key={`${x.postId} ${x.commentId}`} className="min-h-14">
            <span className="flex min-w-0 items-center gap-3">
              <SubjectTile subject={x.subject} className="size-7" />
              <span className="flex min-w-0 flex-col leading-snug">
                {x.commentId ? (
                  <Link to="/apps/$app/comments/$comment" params={{ app, comment: x.commentId }} className={reasonLink}>{x.reason}</Link>
                ) : (
                  <Link to="/apps/$app/posts/$post" params={{ app, post: x.postId }} className={reasonLink}>{x.reason}</Link>
                )}
                <span className="text-xs text-muted-foreground"><Operator id={x.actorId} kind={x.actor === "ACTOR_BACKEND" ? "service" : "user"} /> · <When value={x.time} ago /></span>
              </span>
            </span>
          </ListItem>
        ))}
      </List>
    </Section>
  );
}

const reasonLink = "line-clamp-2 rounded-sm font-medium outline-ring [overflow-wrap:anywhere] hover:text-brand-ink focus-visible:outline-2";

// Setup is what users may report, what an operator reads and what they may do.
function Setup({ app }: { app: string }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const { reportsEnabled, reportKinds } = useApp(app);
  const words = useWords();
  return (
    <Section title={t("overview.setup")} action={<Link to="/apps/$app/settings" params={{ app }} className={moreLink}>{t("overview.toSettings")}</Link>}>
      <div className="flex items-center gap-4">
        <Picture />
        <p className="text-xs text-pretty text-muted-foreground">{t("overview.setupHint")}</p>
      </div>
      <Facts
        items={[
          [t("overview.reporting"), reportsEnabled ? reportKinds.map(words.kind).join(t("common.comma")) : t("overview.off")],
          [t("overview.reading"), t(me.reportedOnly ? "overview.readReported" : me.admin ? "overview.readAll" : "overview.readPublic")],
          [t("overview.you"), [me.admin && t("overview.mayChange"), me.settings && t("overview.maySet")].filter(Boolean).join(" · ") || t("overview.mayRead")],
        ]}
      />
    </Section>
  );
}
