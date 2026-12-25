import { DataTable } from "@luminyra/console/data-table/data-table";
import { useHost } from "@luminyra/console/embed";
import { Filters, PickFilter, RangeFilter, TextFilter } from "@luminyra/console/filters";
import { columns } from "@luminyra/console/lib/table";
import { useFilters } from "@luminyra/console/lib/use-filters";
import { PageHeader } from "@luminyra/console/page-header";
import { Card } from "@luminyra/console/ui/card";
import { Hint, When } from "@luminyra/console/when";
import { getRouteApi, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { actionKey, actions, ActionTile } from "@/components/action-tile";
import { AppName } from "@/components/app-name";
import { Operator } from "@/components/operator";
import { Person } from "@/components/person";
import { useApps } from "@/hooks/use-apps";
import { useWords } from "@/hooks/use-words";
import type { AuditEvent } from "@/lib/api";
import { span } from "@/lib/days";
import { int, short } from "@/lib/format";
import { auditQuery, pageSize, usePages } from "@/lib/queries";

const route = getRouteApi("/audit");

// Audit lists what operators opened, took down, settled and set up, and what
// the apps' backends took down, the newest first.
export function Audit() {
  const { t } = useTranslation();
  const apps = useApps();
  const hosted = !!useHost();
  const search = route.useSearch();
  const { set, put, clear, active, key } = useFilters(search);
  const list = usePages(auditQuery({ app_id: search.app, actor_id: search.operator, action: search.action, resource_id: search.resource, ...span(search.from, search.to) }));
  const col = columns<AuditEvent>();
  const cols = col.columns([
    col.display({
      id: "action",
      header: t("audit.action"),
      cell: ({ row: { original: e } }) => (
        <span className="flex items-center gap-3">
          <ActionTile action={e.action} />
          <span className="flex min-w-0 flex-col gap-0.5 leading-snug">
            <span className="font-medium">{t(actionKey(e.action))}</span>
            <Resource event={e} />
          </span>
        </span>
      ),
    }),
    ...(search.app || apps.length < 2 ? [] : [col.display({ id: "app", header: t("common.app"), cell: ({ row }) => <AppName app={row.original.appId} /> })]),
    col.display({ id: "about", header: t("audit.about"), cell: ({ row }) => <About event={row.original} /> }),
    col.display({ id: "reason", header: t("common.reason"), meta: { className: "sm:max-w-xs", wide: true }, cell: ({ row }) => (row.original.reason ? <span className="text-pretty [overflow-wrap:anywhere]">{row.original.reason}</span> : <span className="text-muted-foreground">—</span>) }),
    col.display({
      id: "operator",
      header: t("audit.operator"),
      cell: ({ row: { original: e } }) => (
        <Hint content={e.clientIp && t("audit.from", { ip: e.clientIp })}>
          <Operator id={e.actorId} kind={e.actorKind} />
        </Hint>
      ),
    }),
    col.display({ id: "time", header: t("common.time"), cell: ({ row }) => <When value={row.original.time} /> }),
  ]);
  return (
    <>
      <PageHeader title={t("nav.pages.audit")} description={t("audit.description")} />
      <Card className="gap-0 py-0">
        <Filters active={active} onClear={clear}>
          <PickFilter label={t("audit.action")} value={search.action} items={actions.map((a) => ({ value: a, label: t(actionKey(a)) }))} onChange={set("action")} />
          {!hosted && apps.length > 1 && <PickFilter label={t("common.app")} value={search.app} items={apps.map((a) => ({ value: a.appId, label: a.name }))} onChange={set("app")} />}
          <TextFilter label={t("audit.operatorId")} value={search.operator} onChange={set("operator")} />
          <TextFilter label={t("audit.resource")} value={search.resource} onChange={set("resource")} className="sm:[&_input]:w-52" />
          <RangeFilter label={t("filters.dates")} from={search.from} to={search.to} onChange={(from, to) => put({ from, to })} />
        </Filters>
        <DataTable error={list.error} key={key} columns={cols} rowId={(e) => e.id} loading={list.loading} empty={active ? t("common.noMatches") : t("audit.empty")} pageSize={pageSize} cursor={list.cursor} />
      </Card>
    </>
  );
}

// Resource is what it was done to, leading to its page, if it has one.
function Resource({ event: { appId: app, resourceType: type, resourceId: id, attributes: { name } } }: { event: AuditEvent }) {
  const link = "w-fit rounded-sm font-mono text-xs font-normal text-link outline-ring hover:underline focus-visible:outline-2";
  if (type === "post") return <Link to="/apps/$app/posts/$post" params={{ app, post: id }} title={id} className={link}>{short(id)}</Link>;
  if (type === "comment") return <Link to="/apps/$app/comments/$comment" params={{ app, comment: id }} title={id} className={link}>{short(id)}</Link>;
  if (type === "case") return <Link to="/apps/$app/reports/$case" params={{ app, case: id }} title={id} className={link}>{short(id)}</Link>;
  if (type === "user") return <Link to="/apps/$app/users/$user" params={{ app, user: id }} title={id} className={link}>{short(id)}</Link>;
  // A key has a name of its own. The rest is of the app, which the page names.
  return type === "key" ? <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{name || id}</span> : null;
}

// About is what else is kept of it: whose it was, what came of a case, and
// which settings were changed.
function About({ event: { appId, attributes: a } }: { event: AuditEvent }) {
  const { t } = useTranslation();
  const words = useWords();
  const said = [
    a.resolution && t(a.resolution === "taken_down" ? "resolutions.RESOLUTION_TAKEN_DOWN" : "resolutions.RESOLUTION_DISMISSED"),
    a.reports && t("cases.reportedBy", { count: int(a.reports) }),
    a.notes && t("audit.notes", { count: int(a.notes) }),
    a.shown === "false" && t("audit.nothingShown"),
    a.enabled && t(a.enabled === "true" ? "audit.enabled" : "audit.disabled"),
    a.fields && t("audit.fields", { names: a.fields.split(", ").map(words.setting).join(t("common.comma")) }),
  ].filter(Boolean);
  if (!a.author && !said.length) return <span className="text-muted-foreground">—</span>;
  return (
    <span className="flex min-w-0 flex-col gap-0.5 leading-snug max-sm:items-end">
      {a.author && <Person app={appId} id={a.author} />}
      {said.length > 0 && <span className="text-xs text-muted-foreground">{said.join(" · ")}</span>}
    </span>
  );
}
