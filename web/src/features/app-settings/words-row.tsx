import { ErrorAlert } from "@luminyra/console/error-alert";
import { Row } from "@luminyra/console/section";
import { buttonVariants } from "@luminyra/console/ui/button";
import { Skeleton } from "@luminyra/console/ui/skeleton";
import { When } from "@luminyra/console/when";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { cn } from "cn";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";

import { useSession } from "@/context/session";
import type { AppSettings, WordList } from "@/lib/api";
import { count, size } from "@/lib/format";
import { wordListQuery } from "@/lib/queries";
import { tally } from "@/lib/words";

import { Unusable } from "./saving";

// Words is the word list in short. It has a page of its own, as it may be long.
export function Words({ of: { app } }: { of: AppSettings }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const q = useQuery(wordListQuery(app.appId));
  return (
    <Row title={t("wordList.title")} description={t("wordList.description")}>
      <ErrorAlert error={q.data ? null : q.error} />
      {q.isPending && <Skeleton className="h-16 rounded-xl" role="status" aria-label={t("common.loading")} />}
      {q.data && (
        <div className="flex flex-col items-start gap-4 text-sm">
          {q.data.problem && <Unusable title={t("wordList.problem")} problem={q.data.problem}>{t("wordList.problemHint")}</Unusable>}
          <Short list={q.data} />
          <Link to="/apps/$app/settings/words" params={{ app: app.appId }} className={cn(buttonVariants({ variant: "outline", size: "sm" }))}>{t(me.settings ? "wordList.edit" : "wordList.open")}</Link>
        </div>
      )}
    </Row>
  );
}

function Short({ list }: { list: WordList }) {
  const { t } = useTranslation();
  const { words, bytes } = useMemo(() => tally(list.words), [list.words]);
  if (!words) return <p className="text-muted-foreground">{t("wordList.empty")}</p>;
  return (
    <p className="flex flex-col gap-0.5">
      <span className="font-medium">{t(`wordList.now.${list.mode}`)}</span>
      <span className="text-muted-foreground">
        {t("wordList.count", { count: words, n: count(words) })} · {size(bytes)} · {t("appSettings.changed")} <When value={list.updateTime ?? undefined} ago />
      </span>
    </p>
  );
}
