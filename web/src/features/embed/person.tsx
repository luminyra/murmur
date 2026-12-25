import type { Person as Of } from "@luminyra/console/embed";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { moreLink } from "@luminyra/console/overview";
import { Section } from "@luminyra/console/section";
import { Skeleton } from "@luminyra/console/ui/skeleton";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { useSession } from "@/context/session";
import { Record } from "@/features/users/record";
import { int, upTo } from "@/lib/format";
import { activityQuery } from "@/lib/queries";

// Person is what murmur knows of one user of one app, for the page about a user
// in a unified console.
export function Person({ app, user }: Of) {
  const { t } = useTranslation();
  const { me } = useSession();
  const served = me.apps.some((a) => a.appId === app);
  const { data: a, error } = useQuery({ ...activityQuery(app, user), enabled: served });
  if (!served) return <p className="text-sm text-muted-foreground">{t("embed.unserved", { name: "murmur" })}</p>;
  if (error && !a) return <ErrorAlert error={error} />;
  if (!a) return <Skeleton className="h-36 rounded-xl" />;
  const known = [a.postCount, a.commentCount, a.reportCount, a.openCaseCount, a.settledCaseCount, a.takenDownPostCount, a.takenDownCommentCount].some((v) => int(v) > 0);
  if (!known) return <Section title={t("users.facts")}><p className="text-sm text-muted-foreground">{t("embedded.nothing")}</p></Section>;
  const figures: [string, string][] = [[t("users.posts"), a.postCount], [t("users.comments"), a.commentCount], [t("users.openCases"), a.openCaseCount], [t("users.settledCases"), a.settledCaseCount]];
  return (
    <div className="flex flex-col gap-5">
      <Section title={t("users.facts")} action={<Link to="/apps/$app/users/$user" params={{ app, user }} className={moreLink}>{t("cases.wholeRecord")}</Link>}>
        <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          {figures.map(([label, value]) => (
            <div key={label} className="min-w-0">
              <dt className="text-xs text-muted-foreground">{label}</dt>
              <dd className="text-xl leading-8 font-semibold tabular-nums">{upTo(value)}</dd>
            </div>
          ))}
        </dl>
      </Section>
      <Record app={app} activity={a} />
    </div>
  );
}
