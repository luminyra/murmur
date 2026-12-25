import { DataTable } from "@luminyra/console/data-table/data-table";
import { columns } from "@luminyra/console/lib/table";
import { useFilters } from "@luminyra/console/lib/use-filters";
import { PageHeader } from "@luminyra/console/page-header";
import { Card } from "@luminyra/console/ui/card";
import { When } from "@luminyra/console/when";
import { getRouteApi, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { Written } from "@/components/excerpt";
import { Audience } from "@/components/marks";
import { ReportedOnly } from "@/components/notices";
import { Person } from "@/components/person";
import { useSub } from "@/components/sub";
import { asked, WrittenFilters } from "@/features/posts/filters";
import type { Comment } from "@/lib/api";
import { commentsQuery, pageSize, usePages } from "@/lib/queries";

const route = getRouteApi("/apps/$app/comments");

// Comments lists the comments of an app in one state, the newest first.
export function Comments() {
  const { t } = useTranslation();
  const { app } = route.useParams();
  const search = route.useSearch();
  const { active, key } = useFilters(search);
  const sub = useSub();
  const list = usePages(commentsQuery(app, asked(search)));
  const col = columns<Comment>();
  const cols = col.columns([
    col.display({ id: "comment", header: t("subjects.comment"), meta: { className: "sm:max-w-md" }, cell: ({ row: { original: c } }) => <Written app={app} of={c} sub={sub(c)} /> }),
    col.display({ id: "author", header: t("common.author"), cell: ({ row }) => <Person app={app} id={row.original.author} /> }),
    col.display({
      id: "on",
      header: t("comments.on"),
      cell: ({ row: { original: c } }) => (
        <span className="flex min-w-0 flex-col gap-0.5 leading-snug max-sm:items-end">
          <Link to="/apps/$app/posts/$post" params={{ app, post: c.postId }} className="w-fit rounded-sm text-link outline-ring hover:underline focus-visible:outline-2">{t("comments.toPost")}</Link>
          <span className="flex min-w-0 items-center gap-1 text-xs whitespace-nowrap text-muted-foreground">{t("comments.by")} <Person app={app} id={c.postAuthor} bare /></span>
        </span>
      ),
    }),
    col.display({ id: "audience", header: t("common.audience"), cell: ({ row }) => <Audience of={row.original} /> }),
    col.display({ id: "time", header: t("common.written"), cell: ({ row }) => <When value={row.original.createTime} /> }),
  ]);
  return (
    <>
      <PageHeader title={t("nav.pages.comments")} description={t("comments.description")} />
      <ReportedOnly className="-mt-2" />
      <Card className="gap-0 py-0">
        <WrittenFilters app={app} search={search} />
        <DataTable error={list.error} key={key} columns={cols} rowId={(c) => c.id} loading={list.loading} empty={list.cursor.hasMore ? t("common.goOn") : active ? t("common.noMatches") : t("comments.none")} pageSize={pageSize} cursor={list.cursor} />
      </Card>
    </>
  );
}
