import { moreLink } from "@luminyra/console/overview";
import { Section } from "@luminyra/console/section";
import { When } from "@luminyra/console/when";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { Notice } from "@/components/notices";
import { useWords } from "@/hooks/use-words";
import type { Comment, Post } from "@/lib/api";
import { int } from "@/lib/format";

// OpenCase leads from a post or a comment to its reports that wait.
export function OpenCase({ app, of: x }: { app: string; of: Post | Comment }) {
  const { t } = useTranslation();
  if (!x.openCaseId) return null;
  return (
    <Section title={t("cases.waitsHere")} className="border-warning/50" action={<Link to="/apps/$app/reports/$case" params={{ app, case: x.openCaseId }} className={moreLink}>{t("cases.look")}</Link>}>
      <p className="text-sm text-pretty">{t("cases.waitsHereNote", { count: int(x.openReportCount) })}</p>
    </Section>
  );
}

// Gone says how a post or a comment was deleted.
export function Gone({ of: x }: { of: Post | Comment }) {
  const { t } = useTranslation();
  const words = useWords();
  const d = x.deletion;
  if (!d) return null;
  return (
    <Notice label={t(`states.${x.state}`)}>
      <p>{t(x.state === "STATE_TAKEN_DOWN" ? "gone.down" : "gone.deleted", { who: words.actor(d.actor) })} · <When value={d.time} /></p>
      {d.reason && <p className="text-muted-foreground">{t("cases.because", { reason: d.reason })}</p>}
    </Notice>
  );
}
