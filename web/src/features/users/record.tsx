import { ErrorAlert } from "@luminyra/console/error-alert";
import { moreLink } from "@luminyra/console/overview";
import { List, ListItem, Section } from "@luminyra/console/section";
import { Button } from "@luminyra/console/ui/button";
import { Spinner } from "@luminyra/console/ui/spinner";
import { When } from "@luminyra/console/when";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { type ReactNode, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { Unsaid, Written } from "@/components/excerpt";
import { Kinds, ResolutionPill } from "@/components/marks";
import { useSub } from "@/components/sub";
import { useMayChange } from "@/context/session";
import { useWords } from "@/hooks/use-words";
import type { Case, Comment, Post, Report, UserActivity } from "@/lib/api";
import { int } from "@/lib/format";
import { downOfQuery, usePages, userReportsQuery } from "@/lib/queries";
import { qk } from "@/lib/query-keys";

// Record is what one user did and what was done about it: the cases about what
// they wrote, what of it was taken down, their latest posts and comments, and
// the reports they made. It is of the page of a user, and of a unified
// console's.
export function Record({ app, activity: a }: { app: string; activity: UserActivity }) {
  const { t } = useTranslation();
  const author = { author: a.userId };
  const settled = int(a.settledCaseCount);
  return (
    <div className="grid grid-cols-1 items-start gap-5 lg:grid-cols-2 [&>*]:flex [&>*]:min-w-0 [&>*]:flex-col [&>*]:gap-5">
      <div>
        <Section flush title={t("users.against")} action={(a.cases.length > 0 || settled > 0) && <Link to="/apps/$app/reports" params={{ app }} search={{ ...author, state: a.cases.length ? undefined : "settled" }} className={moreLink}>{t(a.cases.length ? "users.allOpen" : "users.allSettled")}</Link>}>
          <List empty={!a.cases.length && t(settled ? "users.noneOpen" : "users.neverReported", { count: settled })}>{a.cases.map((c) => <CaseRow key={c.id} app={app} of={c} />)}</List>
        </Section>
        {int(a.takenDownPostCount) + int(a.takenDownCommentCount) > 0 && <Down app={app} activity={a} />}
        <Made app={app} activity={a} />
      </div>
      <div>
        <Section flush title={t("users.latestPosts")} action={a.posts.length > 0 && <Link to="/apps/$app/posts" params={{ app }} search={author} className={moreLink}>{t("users.allPosts")}</Link>}>
          <List empty={!a.posts.length && t("users.noPosts")}>{a.posts.map((p) => <WrittenRow key={p.id} app={app} of={p} />)}</List>
        </Section>
        <Section flush title={t("users.latestComments")} action={a.comments.length > 0 && <Link to="/apps/$app/comments" params={{ app }} search={author} className={moreLink}>{t("users.allComments")}</Link>}>
          <List empty={!a.comments.length && t("users.noComments")}>{a.comments.map((c) => <WrittenRow key={c.id} app={app} of={c} />)}</List>
        </Section>
      </div>
    </div>
  );
}

const row = "items-start py-3";
const Time = ({ value }: { value: string }) => <span className="mt-0.5 shrink-0"><When value={value} ago /></span>;

function CaseRow({ app, of: c }: { app: string; of: Case }) {
  return (
    <ListItem className={row}>
      <Written app={app} of={c} sub={<Kinds kinds={c.kinds} className="mt-1" />} />
      <Time value={c.lastReportTime} />
    </ListItem>
  );
}

function WrittenRow({ app, of: x }: { app: string; of: Post | Comment }) {
  const sub = useSub();
  return (
    <ListItem className={row}>
      <Written app={app} of={x} sub={sub(x)} />
      {!x.deletion && <Time value={x.createTime} />}
    </ListItem>
  );
}

// Down is what of theirs was taken down. Nothing is kept of what it said but
// in the cases about it.
function Down({ app, activity: a }: { app: string; activity: UserActivity }) {
  const { t } = useTranslation();
  const q = useQuery(downOfQuery(app, a.userId));
  const search = { author: a.userId, state: "down" as const };
  return (
    <Section
      flush
      title={t("users.down")}
      action={
        <span className="flex gap-4">
          {int(a.takenDownPostCount) > 0 && <Link to="/apps/$app/posts" params={{ app }} search={search} className={moreLink}>{t("users.downPosts", { count: int(a.takenDownPostCount) })}</Link>}
          {int(a.takenDownCommentCount) > 0 && <Link to="/apps/$app/comments" params={{ app }} search={search} className={moreLink}>{t("users.downComments", { count: int(a.takenDownCommentCount) })}</Link>}
        </span>
      }
    >
      {q.error ? <ErrorAlert error={q.error} className="m-4 w-auto sm:m-5" /> : <List loading={q.isPending}>{q.data?.map((x) => <WrittenRow key={x.id} app={app} of={x} />)}</List>}
    </Section>
  );
}

// Made is the reports they made: the latest, without the notes about what is
// not for everyone, and all of them once an admin asks, which murmur may
// record.
function Made({ app, activity: a }: { app: string; activity: UserActivity }) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const admin = useMayChange();
  const [all, setAll] = useState(() => !!client.getQueryData(qk.userReports(app, a.userId)));
  const { cursor, error, loading } = usePages(userReportsQuery(app, a.userId), all);
  const read = cursor.pages.length;
  useEffect(() => {
    if (read) void client.invalidateQueries({ queryKey: qk.history(app, a.userId) });
  }, [client, read, app, a.userId]);
  const reports = all && read ? cursor.pages.flat() : a.reports;
  const more = all ? cursor.hasMore : int(a.reportCount) > a.reports.length || a.reports.some((r) => r.noteWithheld === "WITHHELD_UNTIL_OPENED");
  const next = (label: ReactNode, ask: () => unknown) => (
    <Button variant="outline" size="sm" className="w-fit" disabled={cursor.loading} onClick={() => void ask()}>
      {cursor.loading && <Spinner />}
      {label}
    </Button>
  );
  return (
    <Section flush title={t("users.made")}>
      <ErrorAlert error={error} className="m-4 w-auto sm:m-5" />
      <List loading={all && loading && !error && !reports.length} empty={!reports.length && t("users.madeNone")}>
        {reports.map((r) => <ReportRow key={r.id} app={app} report={r} />)}
        {more && (
          <li className="flex flex-col gap-2.5 px-4 py-3 sm:px-5">
            {all ? next(t("users.madeMore"), cursor.load) : next(t("users.madeAll", { count: int(a.reportCount) }), () => setAll(true))}
            {admin && <p className="text-xs text-pretty text-muted-foreground">{t("users.madeRecorded")}</p>}
          </li>
        )}
      </List>
    </Section>
  );
}

function ReportRow({ app, report: r }: { app: string; report: Report }) {
  const { t } = useTranslation();
  const words = useWords();
  return (
    <ListItem className={row}>
      <div className="flex min-w-0 flex-col gap-1">
        <span className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
          <Link to="/apps/$app/reports/$case" params={{ app, case: r.caseId }} className="rounded-sm font-medium outline-ring hover:text-brand-ink focus-visible:outline-2">
            {t(r.subject === "SUBJECT_COMMENT" ? "users.madeComment" : "users.madePost", { kind: words.kind(r.kind) })}
          </Link>
          <ResolutionPill resolution={r.resolution} />
        </span>
        {r.noteWithheld !== "WITHHELD_UNSPECIFIED" ? <p><Unsaid why={r.noteWithheld} /></p> : r.note && <p className="text-pretty text-muted-foreground [overflow-wrap:anywhere]">{r.note}</p>}
      </div>
      <Time value={r.createTime} />
    </ListItem>
  );
}
