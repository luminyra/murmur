import { DetailHeader } from "@luminyra/console/detail-header";
import { moreLink } from "@luminyra/console/overview";
import { Section } from "@luminyra/console/section";
import { When } from "@luminyra/console/when";
import { getRouteApi, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { TakeDown } from "@/components/act";
import { Gone, OpenCase } from "@/components/around";
import { OpenFirst } from "@/components/content";
import { detailColumns, Unopened } from "@/components/detail";
import { Excerpt } from "@/components/excerpt";
import { History } from "@/components/history";
import { Audience, StatePill, subjectIcon } from "@/components/marks";
import { ReportedOnly } from "@/components/notices";
import { Person } from "@/components/person";
import { useMayChange } from "@/context/session";
import { useOpenedComment } from "@/hooks/use-opened";
import { count, int } from "@/lib/format";

const route = getRouteApi("/apps/$app/comments/$comment");

export function CommentDetail() {
  const { app, comment } = route.useParams();
  return <Page key={comment} app={app} id={comment} />;
}

// Page is one comment: what it says, what it answers, and what operators did
// with it.
function Page({ app, id }: { app: string; id: string }) {
  const { t } = useTranslation();
  const admin = useMayChange();
  const opened = useOpenedComment(app, id);
  const c = opened.data;
  if (!c) return <Unopened of={opened} id={id} name={t("subjects.comment")} />;
  return (
    <>
      <DetailHeader
        name={t("subjects.comment")}
        icon={subjectIcon("SUBJECT_COMMENT")}
        status={<StatePill state={c.state} />}
        description={<When value={c.createTime} />}
        actions={admin && c.state === "STATE_LIVE" && <TakeDown app={app} of={c} />}
        label={t("comments.facts")}
        facts={[
          [t("common.author"), <Person key="author" app={app} id={c.author} />],
          [t("comments.postBy"), <Person key="post" app={app} id={c.postAuthor} />],
          [t("comments.answers"), c.replyTo ? <Person key="reply" app={app} id={c.replyToAuthor} /> : t("comments.thePost")],
          [t("common.audience"), <Audience key="audience" of={c} whole />],
          [t("comments.replies"), <span key="replies" className="tabular-nums">{count(int(c.replyCount))}</span>],
          ["ID", <span key="id" className="font-mono text-[13px] [overflow-wrap:anywhere]">{c.id}</span>],
        ]}
      />
      <Gone of={c} />
      <ReportedOnly />
      <div className={detailColumns}>
        <div>
          <Section title={t("posts.content")} action={<Link to="/apps/$app/posts/$post" params={{ app, post: c.postId }} className={moreLink}>{t("comments.toPost")}</Link>}>
            {opened.shut ? <OpenFirst of={opened} label={t("opening.open")}>{t("opening.comment")}</OpenFirst> : <p className="max-w-3xl text-[0.9375rem] leading-7 [overflow-wrap:anywhere] whitespace-pre-wrap"><Excerpt of={c} /></p>}
          </Section>
        </div>
        <div>
          <OpenCase app={app} of={c} />
          <History app={app} id={id} />
        </div>
      </div>
    </>
  );
}
