import { zodResolver } from "@hookform/resolvers/zod";
import { ConfirmDialog } from "@luminyra/console/confirm-dialog";
import { DataTable } from "@luminyra/console/data-table/data-table";
import { FormDialog } from "@luminyra/console/form-dialog";
import { FormField } from "@luminyra/console/form-field";
import { columns } from "@luminyra/console/lib/table";
import { SecretDialog } from "@luminyra/console/secret-dialog";
import { Section } from "@luminyra/console/section";
import { Button } from "@luminyra/console/ui/button";
import { Input } from "@luminyra/console/ui/input";
import { When } from "@luminyra/console/when";
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";

import { Operator } from "@/components/operator";
import { useSession } from "@/context/session";
import { api, type AppKey, pathOf } from "@/lib/api";
import { appKeysQuery } from "@/lib/queries";
import { keyName } from "@/lib/schemas";

// How many keys an app may have.
const most = 20;

interface Made {
  name: string;
  secret: string;
}

// Keys are those of an app's backends. A new one is shown once.
export function Keys({ app }: { app: string }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const q = useQuery(appKeysQuery(app));
  const [adding, setAdding] = useState(false);
  const [made, setMade] = useState<Made | null>(null);
  const [gone, setGone] = useState<AppKey>();
  const full = (q.data?.length ?? 0) >= most;
  const col = columns<AppKey>();
  const cols = col.columns([
    col.accessor("name", {
      header: t("appKeys.name"),
      cell: ({ row: { original: k } }) => (
        <span className="flex min-w-0 flex-col leading-snug">
          <span className="font-medium [overflow-wrap:anywhere]">{k.name}</span>
          <code className="text-xs text-muted-foreground">{k.hint}</code>
        </span>
      ),
    }),
    col.accessor("createTime", { header: t("common.created"), cell: ({ getValue }) => <When value={getValue()} /> }),
    col.accessor("createdBy", { header: t("audit.operator"), cell: ({ getValue }) => <Operator id={getValue()} kind={getValue() === "import" ? "system" : "user"} /> }),
    ...(me.settings
      ? [
          col.display({
            id: "actions",
            header: () => <span className="sr-only">{t("common.actions")}</span>,
            meta: { align: "right" },
            cell: ({ row: { original: k } }) => <Button size="sm" variant="quietDanger" aria-label={t("appKeys.revokeOf", { name: k.name })} onClick={() => setGone(k)}>{t("appKeys.revoke")}</Button>,
          }),
        ]
      : []),
  ]);
  return (
    <Section flush title={t("appKeys.title")} description={full ? t("appKeys.full", { max: most }) : t("appKeys.description")} action={me.settings && <Button size="sm" variant="outline" disabled={full || !q.data} onClick={() => setAdding(true)}><Plus />{t("appKeys.new")}</Button>}>
      <DataTable error={q.error} columns={cols} rowId={(k) => k.keyId} data={q.data ?? []} loading={q.isPending} empty={t("appKeys.none")} />
      {adding && <NewKey app={app} onClose={() => setAdding(false)} onMade={setMade} />}
      <SecretDialog value={made?.secret ?? null} title={t("appKeys.made", { name: made?.name ?? "" })} description={t("appKeys.madeHint")} onClose={() => setMade(null)} />
      {gone && <ConfirmDialog open onOpenChange={(open) => !open && setGone(undefined)} title={t("appKeys.revokeTitle", { name: gone.name })} description={t("appKeys.revokeConfirm")} confirmLabel={t("appKeys.revoke")} done={t("appKeys.revoked")} onConfirm={() => api.del(pathOf(app, ["keys", gone.keyId]))} />}
    </Section>
  );
}

function NewKey({ app, onClose, onMade }: { app: string; onClose: () => void; onMade: (made: Made) => void }) {
  const { t } = useTranslation();
  const form = useForm({ resolver: zodResolver(z.object({ name: keyName })), defaultValues: { name: "" } });
  return (
    <FormDialog
      form={form}
      open
      onOpenChange={(open) => !open && onClose()}
      title={t("appKeys.new")}
      submitLabel={t("common.create")}
      done={null}
      onSubmit={async ({ name }) => {
        const { secret } = await api.post<{ secret: string }>(pathOf(app, ["keys"]), { name });
        onMade({ name, secret });
      }}
    >
      <FormField control={form.control} name="name" label={t("appKeys.name")} description={t("appKeys.nameHint")}>
        {(field) => <Input {...field} autoComplete="off" spellCheck={false} placeholder="shop-api" />}
      </FormField>
    </FormDialog>
  );
}
