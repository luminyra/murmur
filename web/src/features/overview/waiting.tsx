import { moreLink, Todo } from "@luminyra/console/overview";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { Excerpt } from "@/components/excerpt";
import { subjectIcon } from "@/components/marks";
import { useWords } from "@/hooks/use-words";
import type { Case } from "@/lib/api";
import { int, relative } from "@/lib/format";

// WaitingCase is an open case as something to do: what was reported, by how
// many and for what, and since when it waits.
export function WaitingCase({ app, of: c }: { app: string; of: Case }) {
  const { t } = useTranslation();
  const words = useWords();
  const Icon = subjectIcon(c.subject);
  const kind = c.kinds[0] ? words.kind(c.kinds[0].kind) : "";
  return (
    <Todo
      icon={<Icon />}
      title={<Excerpt of={c} />}
      action={
        <Link to="/apps/$app/reports/$case" params={{ app, case: c.id }} aria-label={t("cases.lookAt", { kind, count: int(c.reportCount), time: relative(c.firstReportTime) })} className={moreLink}>
          {t("cases.look")}
        </Link>
      }
    >
      {t(c.kinds.length > 1 ? "cases.waitsMore" : "cases.waits", { count: int(c.reportCount), kind, time: relative(c.firstReportTime) })}
    </Todo>
  );
}
