import { DetailHeader } from "@luminyra/console/detail-header";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { Facts } from "@luminyra/console/facts";
import { moreLink } from "@luminyra/console/overview";
import { List, ListItem, Section } from "@luminyra/console/section";
import { Button } from "@luminyra/console/ui/button";
import { Spinner } from "@luminyra/console/ui/spinner";
import { When } from "@luminyra/console/when";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { getRouteApi, Link } from "@tanstack/react-router";
import { useEffect } from "react";
import { useTranslation } from "react-i18next";

import { Settle } from "@/components/act";
import { Content, OpenFirst } from "@/components/content";
import { detailColumns, Unopened } from "@/components/detail";
import { Unsaid } from "@/components/excerpt";
import { History } from "@/components/history";
import { Audience, Kinds, ResolutionPill, StatePill, subjectIcon } from "@/components/marks";
import { Notice } from "@/components/notices";
import { Operator } from "@/components/operator";
import { Person } from "@/components/person";
import { useMayChange } from "@/context/session";
import { type Opened, useOpenedCase } from "@/hooks/use-opened";
import { useWords } from "@/hooks/use-words";
import type { Case } from "@/lib/api";
import { count, int, upTo } from "@/lib/format";
import { activityQuery, caseReportsQuery, forEveryone, usePages } from "@/lib/queries";
import { qk } from "@/lib/query-keys";

const route = getRouteApi("/apps/$app/reports/$case");

export function CaseDetail() {
  const { app, case: id } = route.useParams();
  return <Page key={id} app={app} id={id} />;
}

// Page is one case: what was reported as it was then, who reported it and why,
// what else is known of its author, and for an admin the ways to end it.
function Page({ app, id }: { app: string; id: string }) {
  const { t } = useTranslation();
  const admin = useMayChange();
  const opened = useOpenedCase(app, id);
  const c = opened.data;
  if (!c) return <Unopened of={opened} id={id} name={t("cases.one")} />;
  const comment = c.subject === "SUBJECT_COMMENT";
  const s = c.settlement;
  return (
    <>
      <DetailHeader
        name={t(comment ? "cases.ofComment" : "cases.ofPost")}
        icon={subjectIcon(c.subject)}
        status={<ResolutionPill resolution={s?.resolution ?? "RESOLUTION_UNSPECIFIED"} />}
        description={<Kinds kinds={c.kinds} />}
        actions={admin && !s && <Settle app={app} of={c} />}
        label={t("cases.facts")}
        facts={[
          [t("common.author"), <Person key="author" app={app} id={c.author} />],
          [t("cases.reporters"), <span key="reports" className="font-medium tabular-nums">{t("cases.people", { count: int(c.reportCount) })}</span>],
          [t("common.audience"), <Audience key="audience" of={c.content} whole />],
          [t("cases.now"), <StatePill key="state" state={c.subjectState} />],
          [t("cases.first"), <When key="first" value={c.firstReportTime} />],
          [t("cases.last"), <When key="last" value={c.lastReportTime} />],
        ]}
      />
      {s && (
        <Notice label={t("cases.outcome")}>
          <p>
            {t(s.resolution === "RESOLUTION_DISMISSED" ? "cases.wasDismissed" : "cases.wasDown")} <Operator id={s.actorId} kind={s.actor === "ACTOR_BACKEND" ? "service" : "user"} /> · <When value={s.time} />
          </p>
          <p className="text-muted-foreground">{s.reason ? t("cases.because", { reason: s.reason }) : t("cases.noReason")}</p>
        </Notice>
      )}
      <div className={detailColumns}>
        <div>
          <Section title={t("cases.copy")} description={t(comment ? "cases.copyOfComment" : "cases.copyOfPost")} action={comment ? <Link to="/apps/$app/comments/$comment" params={{ app, comment: c.commentId }} className={moreLink}>{t("cases.toComment")}</Link> : <Link to="/apps/$app/posts/$post" params={{ app, post: c.postId }} className={moreLink}>{t("cases.toPost")}</Link>}>
            {opened.shut ? <OpenFirst of={opened} label={t("opening.open")}>{t("opening.case")}</OpenFirst> : <Content content={c.content} withheld={c.withheld} />}
            <p className="text-xs text-muted-foreground">{t("cases.written")} <When value={c.subjectCreateTime} /></p>
          </Section>
          <Reports app={app} of={c} opened={opened} />
        </div>
        <div>
          <Record app={app} user={c.author} />
          <History app={app} id={id} />
        </div>
      </div>
    </>
  );
}

// Reports is who reported it, for what, and what they wrote. Their notes may
// quote what they are about, and are opened with it.
function Reports({ app, of: c, opened }: { app: string; of: Case; opened: Opened<Case> }) {
  const { t } = useTranslation();
  const words = useWords();
  const admin = useMayChange();
  const { cursor, error, loading } = usePages(caseReportsQuery(app, c.id, admin && !forEveryone(c)), !opened.shut);
  const reports = cursor.pages.flat();
  const client = useQueryClient();
  const read = cursor.pages.length;
  useEffect(() => {
    if (read) void client.invalidateQueries({ queryKey: qk.history(app, c.id) });
  }, [client, read, app, c.id]);
  return (
    <Section flush title={t("cases.who")} description={t("cases.whoHint")}>
      <ErrorAlert error={error} className="m-4 w-auto sm:m-5" />
      {opened.shut ? (
        <List empty={t("cases.whoShut")} />
      ) : (
        !(error && !reports.length) && (
          <List loading={loading} empty={!reports.length && t("cases.nobody")}>
            {reports.map((r) => (
              <ListItem key={r.id} className="items-start py-3">
                <div className="flex min-w-0 flex-col gap-1.5">
                  <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <Person app={app} id={r.reporter} />
                    <span className="font-medium">{words.kind(r.kind)}</span>
                  </span>
                  {r.noteWithheld !== "WITHHELD_UNSPECIFIED" ? <p><Unsaid why={r.noteWithheld} /></p> : r.note && <p className="text-pretty [overflow-wrap:anywhere] whitespace-pre-wrap">{r.note}</p>}
                </div>
                <span className="shrink-0"><When value={r.createTime} /></span>
              </ListItem>
            ))}
            {cursor.hasMore && (
              <li className="px-4 py-3 sm:px-5">
                <Button variant="outline" size="sm" disabled={cursor.loading} onClick={() => void cursor.load()}>
                  {cursor.loading && <Spinner />}
                  {t("cases.more", { count: Math.max(1, int(c.reportCount) - reports.length) })}
                </Button>
              </li>
            )}
          </List>
        )
      )}
    </Section>
  );
}

// Record is what else is known of the author of what was reported, in numbers.
function Record({ app, user }: { app: string; user: string }) {
  const { t } = useTranslation();
  const q = useQuery(activityQuery(app, user));
  const a = q.data;
  const number = (v: string | undefined, bad?: boolean) => <span className={`font-medium tabular-nums ${bad && int(v) ? "text-destructive" : ""}`}>{upTo(v)}</span>;
  const gone = int(a?.takenDownPostCount) + int(a?.takenDownCommentCount);
  return (
    <Section flush={!a} title={t("cases.author")} action={<Link to="/apps/$app/users/$user" params={{ app, user }} className={moreLink}>{t("cases.wholeRecord")}</Link>}>
      {q.error && !a ? (
        <ErrorAlert error={q.error} className="m-4 w-auto sm:m-5" />
      ) : !a ? (
        <List loading />
      ) : (
        <Facts
          align="end"
          items={[
            [t("users.posts"), number(a.postCount)],
            [t("users.comments"), number(a.commentCount)],
            [t("users.down"), <span key="down" className={`font-medium tabular-nums ${gone ? "text-destructive" : ""}`}>{count(gone)}</span>],
            [t("users.openCases"), number(a.openCaseCount)],
            [t("users.settledCases"), number(a.settledCaseCount)],
          ]}
        />
      )}
    </Section>
  );
}

