import { Filters, RangeFilter, TextFilter } from "@luminyra/console/filters";
import { useFilters } from "@luminyra/console/lib/use-filters";
import { moreLink } from "@luminyra/console/overview";
import { Segmented } from "@luminyra/console/segmented";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { PersonMark } from "@/components/person";
import { span } from "@/lib/days";
import { kindOfId } from "@/lib/id";

// What the lists of posts and of comments are narrowed by, in the address.
export interface Search extends Record<string, string | undefined> {
  author?: string;
  audience?: string;
  state?: "deleted" | "down";
  from?: string;
  to?: string;
}

const states = { deleted: "STATE_DELETED", down: "STATE_TAKEN_DOWN" } as const;

// asked is the same as murmur takes it.
export const asked = (s: Search) => ({ author: s.author, audience: s.audience, state: s.state && states[s.state], ...span(s.from, s.to) });

// WrittenFilters is the line of filters over posts or comments. With an
// author, it leads to all that is known of them.
export function WrittenFilters({ app, search }: { app: string; search: Search }) {
  const { t } = useTranslation();
  const { set, put, clear, active } = useFilters(search);
  return (
    <>
      <Filters
        active={active}
        onClear={clear}
        quick={
          <Segmented
            size="sm"
            label={t("common.state")}
            value={search.state ?? "live"}
            onChange={(v) => put({ state: v === "live" ? undefined : v })}
            items={[{ value: "live", label: t("states.STATE_LIVE") }, { value: "deleted", label: t("states.STATE_DELETED") }, { value: "down", label: t("states.STATE_TAKEN_DOWN") }]}
          />
        }
        search={<TextFilter search label={t("common.authorId")} value={search.author} onChange={set("author")} />}
      >
        <TextFilter label={t("common.audienceName")} value={search.audience} onChange={set("audience")} className="sm:[&_input]:w-44" />
        <RangeFilter label={t("filters.dates")} from={search.from} to={search.to} onChange={(from, to) => put({ from, to })} />
      </Filters>
      {search.author && kindOfId(search.author) === "user" && (
        <p className="flex items-center gap-2.5 border-b px-4 py-2.5 text-sm sm:px-5">
          <PersonMark id={search.author} className="size-6 [&_svg]:size-3.5" />
          <span className="min-w-0 flex-1 truncate text-muted-foreground">{t("users.onlyOf")}</span>
          <Link to="/apps/$app/users/$user" params={{ app, user: search.author }} className={moreLink}>{t("cases.wholeRecord")}</Link>
        </p>
      )}
    </>
  );
}
