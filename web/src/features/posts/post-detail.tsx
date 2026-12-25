import { DetailHeader } from "@luminyra/console/detail-header";
import { Section } from "@luminyra/console/section";
import { When } from "@luminyra/console/when";
import { getRouteApi } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { TakeDown } from "@/components/act";
import { Gone, OpenCase } from "@/components/around";
import { Content, OpenFirst } from "@/components/content";
import { detailColumns, Unopened } from "@/components/detail";
import { History } from "@/components/history";
import { Audience, StatePill, subjectIcon } from "@/components/marks";
import { ReportedOnly } from "@/components/notices";
import { Person } from "@/components/person";
import { useMayChange } from "@/context/session";
import { useOpenedPost } from "@/hooks/use-opened";
import { useWords } from "@/hooks/use-words";
import { count, int } from "@/lib/format";

import { PostComments } from "./post-comments";

const route = getRouteApi("/apps/$app/posts/$post");

export function PostDetail() {
  const { app, post } = route.useParams();
  return <Page key={post} app={app} id={post} />;
}

// Page is one post: what it says, for whom, what came of it, and what operators
// did with it.
function Page({ app, id }: { app: string; id: string }) {
  const { t } = useTranslation();
  const words = useWords();
  const admin = useMayChange();
  const opened = useOpenedPost(app, id);
  const p = opened.data;
  if (!p) return <Unopened of={opened} id={id} name={t("subjects.post")} />;
  const live = p.state === "STATE_LIVE";
  return (
    <>
      <DetailHeader
        name={t("subjects.post")}
        icon={subjectIcon("SUBJECT_POST")}
        status={<StatePill state={p.state} />}
        description={<When value={p.createTime} />}
        actions={admin && live && <TakeDown app={app} of={p} />}
        label={t("posts.facts")}
        facts={[
          [t("common.author"), <Person key="author" app={app} id={p.author} />],
          [t("common.audience"), <Audience key="audience" of={p.content} whole />],
          [t("posts.how"), t(p.byBackend ? "posts.byBackend" : "posts.byAuthor")],
          [t("nav.pages.comments"), <span key="comments" className="tabular-nums">{count(int(p.commentCount))}</span>],
          [t("posts.reactions"), p.reactions.length > 0 && <span key="reactions" className="flex flex-wrap gap-x-3 tabular-nums">{p.reactions.map((r) => <span key={r.reaction}>{words.reaction(r.reaction)} {count(int(r.count))}</span>)}</span>],
          ["ID", <span key="id" className="font-mono text-[13px] [overflow-wrap:anywhere]">{p.id}</span>],
        ]}
      />
      <Gone of={p} />
      <ReportedOnly />
      <div className={detailColumns}>
        <div>
          <Section title={t("posts.content")}>{opened.shut ? <OpenFirst of={opened} label={t("opening.open")}>{t(p.content.visibility === "VISIBILITY_AUTHOR" ? "opening.own" : "opening.post", { names: p.content.audiences.join(", ") })}</OpenFirst> : <Content content={p.content} withheld={p.withheld} />}</Section>
          {live && <PostComments app={app} post={p} />}
        </div>
        <div>
          <OpenCase app={app} of={p} />
          <History app={app} id={id} />
        </div>
      </div>
    </>
  );
}
