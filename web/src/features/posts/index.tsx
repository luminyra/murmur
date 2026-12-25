import { DataTable } from "@luminyra/console/data-table/data-table";
import { columns } from "@luminyra/console/lib/table";
import { useFilters } from "@luminyra/console/lib/use-filters";
import { PageHeader } from "@luminyra/console/page-header";
import { Card } from "@luminyra/console/ui/card";
import { When } from "@luminyra/console/when";
import { getRouteApi } from "@tanstack/react-router";
import { Heart, MessageSquare } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Written } from "@/components/excerpt";
import { Audience } from "@/components/marks";
import { ReportedOnly } from "@/components/notices";
import { Person } from "@/components/person";
import { useSub } from "@/components/sub";
import type { Post } from "@/lib/api";
import { count, int } from "@/lib/format";
import { pageSize, postsQuery, usePages } from "@/lib/queries";

import { asked, WrittenFilters } from "./filters";

const route = getRouteApi("/apps/$app/posts");

// Posts lists the posts of an app in one state, the newest first.
export function Posts() {
  const { t } = useTranslation();
  const { app } = route.useParams();
  const search = route.useSearch();
  const { active, key } = useFilters(search);
  const sub = useSub();
  const list = usePages(postsQuery(app, asked(search)));
  const col = columns<Post>();
  const cols = col.columns([
    col.display({ id: "post", header: t("subjects.post"), meta: { className: "sm:max-w-md" }, cell: ({ row: { original: p } }) => <Written app={app} of={p} sub={sub(p)} /> }),
    col.display({ id: "author", header: t("common.author"), cell: ({ row }) => <Person app={app} id={row.original.author} /> }),
    col.display({ id: "audience", header: t("common.audience"), cell: ({ row }) => <Audience of={row.original.content} /> }),
    col.display({ id: "echo", header: t("posts.echo"), cell: ({ row }) => <Echo post={row.original} /> }),
    col.display({ id: "time", header: t("common.written"), cell: ({ row }) => <When value={row.original.createTime} /> }),
  ]);
  return (
    <>
      <PageHeader title={t("nav.pages.posts")} description={t("posts.description")} />
      <ReportedOnly className="-mt-2" />
      <Card className="gap-0 py-0">
        <WrittenFilters app={app} search={search} />
        <DataTable error={list.error} key={key} columns={cols} rowId={(p) => p.id} loading={list.loading} empty={list.cursor.hasMore ? t("common.goOn") : active ? t("common.noMatches") : t("posts.none")} pageSize={pageSize} cursor={list.cursor} />
      </Card>
    </>
  );
}

// Echo is how many answered a post, and how many reacted to it.
function Echo({ post: p }: { post: Post }) {
  const { t } = useTranslation();
  const reactions = p.reactions.reduce((n, r) => n + int(r.count), 0);
  return (
    <span className="inline-flex items-center gap-3 whitespace-nowrap text-muted-foreground tabular-nums">
      <span className="inline-flex items-center gap-1" title={t("nav.pages.comments")}><MessageSquare className="size-3.5" aria-hidden="true" /><span className="sr-only">{t("nav.pages.comments")}</span>{count(int(p.commentCount))}</span>
      <span className="inline-flex items-center gap-1" title={t("posts.reactions")}><Heart className="size-3.5" aria-hidden="true" /><span className="sr-only">{t("posts.reactions")}</span>{count(reactions)}</span>
    </span>
  );
}
