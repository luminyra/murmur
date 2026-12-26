import { zodResolver } from "@hookform/resolvers/zod";
import { StatusPill } from "@luminyra/console/cells";
import { ConfirmDialog } from "@luminyra/console/confirm-dialog";
import { CopyButton } from "@luminyra/console/copy-button";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { FormDialog } from "@luminyra/console/form-dialog";
import { FormField } from "@luminyra/console/form-field";
import { useAction } from "@luminyra/console/lib/use-action";
import { PageHeader } from "@luminyra/console/page-header";
import { Row, Settings } from "@luminyra/console/section";
import { Button } from "@luminyra/console/ui/button";
import { Input } from "@luminyra/console/ui/input";
import { Skeleton } from "@luminyra/console/ui/skeleton";
import { useQuery } from "@tanstack/react-query";
import { getRouteApi } from "@tanstack/react-router";
import { Trash2 } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { z } from "zod";

import { Unsaved, useUnsaved } from "@/components/unsaved";
import { useSession } from "@/context/session";
import { useApp } from "@/hooks/use-apps";
import { useKnownApps } from "@/hooks/use-known-apps";
import { api, type AppSettings, pathOf } from "@/lib/api";
import { appSettingsQuery } from "@/lib/queries";

import { useMayEdit, useSaveApp } from "./group";
import { Keys } from "./keys";
import { Limits } from "./limits";
import { NeedsRole } from "./needs-role";
import { Files, Reactions, Reporting, Taking } from "./rules";
import { Unusable } from "./saving";
import { WardKey } from "./ward-key";
import { Webhook } from "./webhook";
import { Words } from "./words-row";

const page = getRouteApi("/apps/$app/settings");

// AppSettingsPage is how murmur serves an app: what its users may do, what is
// checked, and how its backend and murmur reach each other.
export function AppSettingsPage() {
  const { t } = useTranslation();
  const { app } = page.useParams();
  const q = useQuery(appSettingsQuery(app));
  return (
    <Unsaved>
      <PageHeader title={t("nav.pages.settings")} description={t("appSettings.description")} />
      <div className="flex flex-col gap-5">
        <NeedsRole />
        <ErrorAlert error={q.data ? null : q.error} />
        {q.isPending && <Skeleton className="h-96 rounded-xl" role="status" aria-label={t("common.loading")} />}
        {q.data && <Shown key={app} settings={q.data} />}
      </div>
    </Unsaved>
  );
}

function Shown({ settings: s }: { settings: AppSettings }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const id = s.app.appId;
  return (
    <>
      {s.app.problem && <Problem of={s} />}
      <Settings>
        <Row title={t("appSettings.id")}>
          <span className="flex min-w-0 items-center gap-1 text-sm">
            <code className="min-w-0 break-all">{id}</code>
            <CopyButton value={id} compact />
          </span>
        </Row>
        <Status of={s} />
      </Settings>
      {/* Of an app without rules in use, there is nothing to show. */}
      {!s.app.stopped && (
        <Settings>
          <Reactions of={s} />
          <Reporting of={s} />
          <Taking of={s} />
          <Files of={s} />
          <Limits of={s} />
        </Settings>
      )}
      <Settings>
        <Words of={s} />
        <Webhook of={s} />
      </Settings>
      <Keys app={id} />
      <Settings>
        <WardKey of={s} />
      </Settings>
      {me.settings && <Delete of={s} />}
    </>
  );
}

function Status({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  const { name } = useApp(s.app.appId);
  const may = useMayEdit(s);
  const save = useSaveApp(s.app.appId);
  const [stopping, setStopping] = useState(false);
  const start = useAction({ mutationFn: () => save({ enabled: true }), onSuccess: () => toast.success(t("appSettings.turnedOn")) });
  const on = s.app.enabled;
  return (
    <Row title={t("appSettings.status")} description={t("appSettings.statusHint")}>
      <span className="flex flex-wrap items-center gap-3">
        <StatusPill tone={!on ? "warn" : s.app.stopped ? "bad" : "ok"}>{t(!on ? "appSettings.off" : s.app.stopped ? "appSettings.unserved" : "appSettings.on")}</StatusPill>
        {may && <Button size="sm" variant="outline" disabled={start.isPending} onClick={() => (on ? setStopping(true) : start.mutate())}>{t(on ? "appSettings.turnOff" : "appSettings.turnOn")}</Button>}
      </span>
      <ConfirmDialog open={stopping} onOpenChange={setStopping} title={t("appSettings.turnOffTitle", { name })} description={t("appSettings.turnOffConfirm")} confirmLabel={t("appSettings.turnOff")} done={t("appSettings.turnedOff")} onConfirm={() => save({ enabled: false })} />
    </Row>
  );
}

// Problem says that murmur cannot use what is stored of the app, and what it
// does meanwhile. Saving writes over it with what is in use.
function Problem({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const save = useSaveApp(s.app.appId);
  const { stopped, problem } = s.app;
  return (
    <Unusable
      title={t("appSettings.problem")}
      problem={problem}
      action={
        me.settings && (
          <ConfirmDialog
            trigger={<Button size="sm" variant="outline">{t("appSettings.repair")}</Button>}
            tone="default"
            title={t("appSettings.repairTitle")}
            description={t(stopped ? "appSettings.repairEmpty" : "appSettings.repairKept")}
            confirmLabel={t("common.save")}
            done={t("appSettings.repaired")}
            onConfirm={() => save({})}
          />
        )
      }
    >
      {t(stopped ? "appSettings.stopped" : "appSettings.kept")}
    </Unusable>
  );
}

function Delete({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <Settings>
      <Row title={t("deleteApp.title")} description={t("deleteApp.description")}>
        <Button size="sm" variant="destructive" onClick={() => setOpen(true)}><Trash2 />{t("deleteApp.title")}</Button>
        {open && <DeleteDialog id={s.app.appId} onClose={() => setOpen(false)} />}
      </Row>
    </Settings>
  );
}

function DeleteDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation();
  const { name } = useApp(id);
  const navigate = page.useNavigate();
  const known = useKnownApps();
  const forget = useUnsaved(false);
  const form = useForm({ resolver: zodResolver(z.object({ id: z.string().refine((v) => v.trim() === id, { error: () => t("deleteApp.wrong") }) })), defaultValues: { id: "" } });
  return (
    <FormDialog
      form={form}
      open
      onOpenChange={(open) => !open && onClose()}
      title={t("deleteApp.ask", { name })}
      description={t("deleteApp.confirm")}
      submitLabel={t("common.delete")}
      done={t("deleteApp.done")}
      destructive
      onSubmit={async () => {
        await api.del(pathOf(id, []));
        forget();
        known.drop(id);
        void navigate({ to: "/" });
      }}
    >
      <FormField control={form.control} name="id" label={t("deleteApp.type")} description={<code className="break-all">{id}</code>}>
        {(field) => <Input {...field} autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" />}
      </FormField>
    </FormDialog>
  );
}
