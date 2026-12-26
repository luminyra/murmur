import { zodResolver } from "@hookform/resolvers/zod";
import { ConfirmDialog } from "@luminyra/console/confirm-dialog";
import { FormDialog } from "@luminyra/console/form-dialog";
import { FormField } from "@luminyra/console/form-field";
import { Row } from "@luminyra/console/section";
import { Button } from "@luminyra/console/ui/button";
import { Input } from "@luminyra/console/ui/input";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";

import { api, type AppSettings, pathOf } from "@/lib/api";
import { appSettingsQuery } from "@/lib/queries";
import { required } from "@/lib/schemas";

import { useMayEdit } from "./group";
import { Unusable } from "./saving";

// WardKey is the key with which murmur asks ward which of the app's users were
// deleted. It is written and never read.
export function WardKey({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  const may = useMayEdit(s);
  const client = useQueryClient();
  const [open, setOpen] = useState(false);
  const has = !!s.wardKeyHint;
  const set = async (key: string) => void client.setQueryData(appSettingsQuery(s.app.appId).queryKey, await api.post<AppSettings>(pathOf(s.app.appId, [], "setWardKey"), { key }));
  return (
    <Row title={t("wardKey.title")} description={t("wardKey.description")}>
      <div className="flex flex-col gap-4 text-sm">
        {s.wardKeyProblem && <Unusable title={t("wardKey.problem")} problem={s.wardKeyProblem}>{t("wardKey.problemHint")}</Unusable>}
        <div className="flex flex-wrap items-center gap-2">
          <span className={has ? "mr-1 font-mono text-[13px]" : "mr-1 text-muted-foreground"}>{has ? t("wardKey.saved", { hint: s.wardKeyHint }) : t("wardKey.none")}</span>
          {may && <Button size="sm" variant="outline" onClick={() => setOpen(true)}>{t(has ? "wardKey.replace" : "wardKey.set")}</Button>}
          {may && has && <ConfirmDialog trigger={<Button size="sm" variant="quietDanger">{t("wardKey.remove")}</Button>} title={t("wardKey.removeTitle")} description={t("wardKey.removeConfirm")} confirmLabel={t("wardKey.remove")} done={t("wardKey.removed")} onConfirm={() => set("")} />}
        </div>
      </div>
      {open && <NewWardKey title={t(has ? "wardKey.replace" : "wardKey.set")} onClose={() => setOpen(false)} onSubmit={set} />}
    </Row>
  );
}

function NewWardKey({ title, onClose, onSubmit }: { title: string; onClose: () => void; onSubmit: (key: string) => Promise<unknown> }) {
  const { t } = useTranslation();
  const form = useForm({ resolver: zodResolver(z.object({ key: required })), defaultValues: { key: "" } });
  return (
    <FormDialog form={form} open onOpenChange={(open) => !open && onClose()} title={title} description={t("wardKey.checked")} onSubmit={({ key }) => onSubmit(key)}>
      <FormField control={form.control} name="key" label={t("wardKey.label")}>
        {(field) => <Input {...field} type="password" autoComplete="new-password" spellCheck={false} placeholder="rk_…" />}
      </FormField>
    </FormDialog>
  );
}
