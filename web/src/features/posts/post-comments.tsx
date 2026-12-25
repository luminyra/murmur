import { ErrorAlert } from "@luminyra/console/error-alert";
import { List, ListItem, Section } from "@luminyra/console/section";
import { Badge } from "@luminyra/console/ui/badge";
import { Button } from "@luminyra/console/ui/button";
import { Spinner } from "@luminyra/console/ui/spinner";
import { When } from "@luminyra/console/when";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { TakeDown } from "@/components/act";
import { OpenFirst } from "@/components/content";
import { Excerpt } from "@/components/excerpt";
import { StatePill } from "@/components/marks";
import { Person } from "@/components/person";
import { useMayChange } from "@/context/session";
import type { Comment, Post } from "@/lib/api";
import { int } from "@/lib/format";
import { forEveryone, postCommentsQuery, usePages } from "@/lib/queries";
import { qk } from "@/lib/query-keys";

// PostComments is what was said to a post, the oldest first. Of a post that is
// not for everyone, an admin asks for them apart: each page is recorded.
export function PostComments({ app, post: p }: { app: string; post: Post }) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const recorded = useMayChange() && !forEveryone(p);
  const [asked, setAsked] = useState(() => !recorded || !!client.getQueryData(qk.postComments(app, p.id)));
  const { cursor, error, loading } = usePages(postCommentsQuery(app, p.id, recorded), asked);
  const read = cursor.pages.length;
  useEffect(() => {
    if (recorded && read) void client.invalidateQueries({ queryKey: qk.history(app, p.id) });
  }, [client, recorded, read, app, p.id]);
  const comments = cursor.pages.flat();
  if (!asked) {
    return (
      <Section flush={!int(p.commentCount)} title={t("nav.pages.comments")}>
        {int(p.commentCount) ? <OpenFirst of={{ open: () => setAsked(true), opening: false, error: null }} label={t("opening.comments", { count: int(p.commentCount) })}>{t("opening.commentsNote")}</OpenFirst> : <List empty={t("posts.noComments")} />}
      </Section>
    );
  }
  return (
    <Section flush title={t("nav.pages.comments")} description={t("posts.commentsHint")}>
      <ErrorAlert error={error} className="m-4 w-auto sm:m-5" />
      {!(error && !comments.length) && (
        <List loading={loading} empty={!comments.length && t("posts.noComments")}>
          {comments.map((c) => <Row key={c.id} app={app} comment={c} />)}
          {cursor.hasMore && (
            <li className="px-4 py-3 sm:px-5">
              <Button variant="outline" size="sm" disabled={cursor.loading} onClick={() => void cursor.load()}>
                {cursor.loading && <Spinner />}
                {t(recorded ? "posts.moreRecorded" : "posts.more")}
              </Button>
            </li>
          )}
        </List>
      )}
    </Section>
  );
}

function Row({ app, comment: c }: { app: string; comment: Comment }) {
  const { t } = useTranslation();
  const admin = useMayChange();
  return (
    <ListItem className="items-start py-3">
      <div className="flex min-w-0 flex-col gap-1.5">
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <Person app={app} id={c.author} />
          {c.replyTo && <span className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">{t("comments.answers")} <Person app={app} id={c.replyToAuthor} bare /></span>}
          {c.state !== "STATE_LIVE" && <StatePill state={c.state} />}
          {c.openCaseId && <Link to="/apps/$app/reports/$case" params={{ app, case: c.openCaseId }} className="rounded-sm outline-ring focus-visible:outline-2"><Badge variant="warning">{t("cases.reportedBy", { count: int(c.openReportCount) })}</Badge></Link>}
        </span>
        <p className="[overflow-wrap:anywhere] whitespace-pre-wrap"><Excerpt of={c} /></p>
        <span className="flex items-center gap-3 text-xs">
          <When value={c.createTime} />
          <Link to="/apps/$app/comments/$comment" params={{ app, comment: c.id }} className="rounded-sm text-link outline-ring hover:underline focus-visible:outline-2">{t("comments.look")}</Link>
        </span>
      </div>
      {admin && c.state === "STATE_LIVE" && <TakeDown app={app} of={c} size="sm" />}
    </ListItem>
  );
}
