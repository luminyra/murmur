import { ErrorAlert } from "@luminyra/console/error-alert";
import { moreLink } from "@luminyra/console/overview";
import { List, ListItem, Section } from "@luminyra/console/section";
import { When } from "@luminyra/console/when";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { actionKey, ActionTile } from "@/components/action-tile";
import { Operator } from "@/components/operator";
import { historyQuery } from "@/lib/queries";

// History is who opened something, and who did something about it, the last
// first.
export function History({ app, id }: { app: string; id: string }) {
  const { t } = useTranslation();
  const q = useQuery(historyQuery(app, id));
  const events = q.data?.events ?? [];
  return (
    <Section flush title={t("history.title")} action={q.data?.more && <Link to="/audit" search={{ app, resource: id }} className={moreLink}>{t("history.all")}</Link>}>
      {q.error ? (
        <ErrorAlert error={q.error} className="m-4 w-auto sm:m-5" />
      ) : (
        <List loading={q.isPending} empty={!events.length && t("history.none")}>
          {events.map((e) => (
            <ListItem key={e.id} className="min-h-14">
              <span className="flex min-w-0 items-center gap-3">
                <ActionTile action={e.action} />
                <span className="flex min-w-0 flex-col leading-snug">
                  <span className="font-medium">{t(actionKey(e.action))}</span>
                  <span className="text-xs text-muted-foreground"><Operator id={e.actorId} kind={e.actorKind} /></span>
                </span>
              </span>
              <When value={e.time} />
            </ListItem>
          ))}
        </List>
      )}
    </Section>
  );
}
