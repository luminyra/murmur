import { type Row, TimeChart } from "@luminyra/console/charts/time-chart";
import { useTranslation } from "react-i18next";

import { subjectColor } from "@/components/marks";
import type { DayCount } from "@/lib/api";
import { count, int } from "@/lib/format";

// Daily is what was posted each day. It draws with Recharts, and so is a chunk
// of its own that the page does not wait for.
export function Daily({ days }: { days: DayCount[] }) {
  const { t } = useTranslation();
  return (
    <TimeChart
      kind="bar"
      data={days.map((d): Row => ({ x: d.date, posts: int(d.postCount), comments: int(d.commentCount) }))}
      series={[
        { key: "posts", label: t("nav.pages.posts"), color: subjectColor("SUBJECT_POST") },
        { key: "comments", label: t("nav.pages.comments"), color: subjectColor("SUBJECT_COMMENT") },
      ]}
      format={count}
      height={240}
      empty={t("overview.quiet")}
    />
  );
}
