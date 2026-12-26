import { DataTable } from "@luminyra/console/data-table/data-table";
import { Filters, TextFilter } from "@luminyra/console/filters";
import { columns } from "@luminyra/console/lib/table";
import { useFilters } from "@luminyra/console/lib/use-filters";
import { PageHeader } from "@luminyra/console/page-header";
import { Segmented } from "@luminyra/console/segmented";
import { Card } from "@luminyra/console/ui/card";
import { When } from "@luminyra/console/when";
import { getRouteApi } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { Written } from "@/components/excerpt";
import { Kinds, ResolutionPill, StatePill } from "@/components/marks";
import { ReportsOff } from "@/components/notices";
import { Operator } from "@/components/operator";
import { Person } from "@/components/person";
import { useApp } from "@/hooks/use-apps";
import type { Case } from "@/lib/api";
import { count, int } from "@/lib/format";
import { casesQuery, pageSize, usePages } from "@/lib/queries";

const route = getRouteApi("/apps/$app/reports");

// Reports is the queue: each post or comment that was reported once, with all
// its reports, the last reported first; or those that were settled.
export function Reports() {
  const { t } = useTranslation();
  const { app } = route.useParams();
  const search = route.useSearch();
  const { put, set, clear, active, key } = useFilters(search);
  const { reportsEnabled } = useApp(app);
  const settled = search.state === "settled";
  const list = usePages(casesQuery(app, { settled: settled ? "true" : undefined, author: search.author }));
  const col = columns<Case>();
  const cols = col.columns([
    col.display({
      id: "what",
      header: t("cases.what"),
      meta: { className: "sm:max-w-96" },
      cell: ({ row: { original: c } }) => <Written app={app} of={c} sub={c.settlement?.reason && t("cases.because", { reason: c.settlement.reason })} />,
    }),
    col.display({ id: "kinds", header: t("cases.for"), cell: ({ row }) => <Kinds kinds={row.original.kinds} className="max-sm:justify-end" /> }),
    col.display({ id: "count", header: t("cases.reporters"), meta: { align: "right" }, cell: ({ row }) => <span className="font-medium">{count(int(row.original.reportCount))}</span> }),
    col.display({ id: "author", header: t("common.author"), cell: ({ row }) => <Person app={app} id={row.original.author} /> }),
    ...(settled
      ? [
          col.display({ id: "outcome", header: t("cases.outcome"), cell: ({ row: { original: c } }) => c.settlement && <ResolutionPill resolution={c.settlement.resolution} /> }),
          col.display({ id: "who", header: t("cases.settledBy"), cell: ({ row: { original: { settlement: s } } }) => s && <Operator id={s.actorId} kind={s.actor === "ACTOR_BACKEND" ? "service" : "user"} /> }),
          col.display({ id: "time", header: t("cases.settledAt"), cell: ({ row }) => <When value={row.original.settlement?.time} /> }),
        ]
      : [
          col.display({ id: "state", header: t("cases.now"), cell: ({ row }) => <StatePill state={row.original.subjectState} /> }),
          col.display({ id: "time", header: t("cases.last"), cell: ({ row }) => <When value={row.original.lastReportTime} ago /> }),
        ]),
  ]);
  return (
    <>
      <PageHeader title={t("nav.pages.reports")} description={`${t("cases.description")} ${t(settled ? "cases.settledFirst" : "cases.openFirst")}`} />
      {!reportsEnabled && <ReportsOff app={app} />}
      <Card className="gap-0 py-0">
        <Filters
          active={active}
          onClear={clear}
          quick={<Segmented size="sm" label={t("cases.show")} value={settled ? "settled" : "open"} onChange={(v) => put({ state: v === "settled" ? v : undefined })} items={[{ value: "open", label: t("cases.open") }, { value: "settled", label: t("cases.settled") }]} />}
          search={<TextFilter search label={t("common.authorId")} value={search.author} onChange={set("author")} />}
        />
        <DataTable error={list.error} key={key} columns={cols} rowId={(c) => c.id} loading={list.loading} empty={search.author ? t("common.noMatches") : t(settled ? "cases.noneSettled" : "cases.allDone")} pageSize={pageSize} cursor={list.cursor} />
      </Card>
    </>
  );
}
