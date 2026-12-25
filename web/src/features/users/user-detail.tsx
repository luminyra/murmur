import { DetailError, DetailHeader, DetailHeaderSkeleton } from "@luminyra/console/detail-header";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { Copyable } from "@luminyra/console/facts";
import { useQuery } from "@tanstack/react-query";
import { getRouteApi } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { History } from "@/components/history";
import { Notice, ReportedOnly } from "@/components/notices";
import { PersonMark } from "@/components/person";
import { short, upTo, when } from "@/lib/format";
import { activityQuery } from "@/lib/queries";

import { Record } from "./record";

const route = getRouteApi("/apps/$app/users/$user");

// UserDetail is what murmur knows of one user of an app.
export function UserDetail() {
  const { t } = useTranslation();
  const { app, user } = route.useParams();
  const q = useQuery(activityQuery(app, user));
  const a = q.data;
  if (!a) return q.error ? <DetailError name={short(user)} error={q.error} /> : <DetailHeaderSkeleton name={short(user)} />;
  const number = (v: string) => <span className="font-medium tabular-nums">{upTo(v)}</span>;
  return (
    <>
      <ErrorAlert error={q.error} className="mb-5" />
      <DetailHeader
        name={short(user)}
        nameClassName="font-mono"
        avatar={<PersonMark id={user} className="size-12 [&_svg]:size-5" />}
        description={<Copyable value={user} />}
        label={t("users.facts")}
        factsClassName="grid-cols-2 lg:grid-cols-4"
        facts={[
          [t("users.posts"), number(a.postCount)],
          [t("users.comments"), number(a.commentCount)],
          [t("users.subscribers"), number(a.subscriberCount)],
          [t("users.subscriptions"), number(a.subscriptionCount)],
        ]}
      />
      {a.deleteTime && <Notice label={t("users.gone")}><p>{t("users.goneNote", { time: when(a.deleteTime) })}</p></Notice>}
      <ReportedOnly />
      <div className="flex flex-col gap-5">
        <Record app={app} activity={a} />
        <History app={app} id={user} />
      </div>
    </>
  );
}
