import { zodResolver } from "@hookform/resolvers/zod";
import { FormDialog } from "@luminyra/console/form-dialog";
import { FormField } from "@luminyra/console/form-field";
import { Button } from "@luminyra/console/ui/button";
import { Input } from "@luminyra/console/ui/input";
import { useNavigate } from "@tanstack/react-router";
import { Plus } from "lucide-react";
import { type ComponentProps, useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";

import { useSession } from "@/context/session";
import { useKnownApps } from "@/hooks/use-known-apps";
import { api, type AppSettings } from "@/lib/api";
import { required } from "@/lib/schemas";

// AddApp has murmur serve another app of ward, appId if it is known, and goes on
// to its settings.
export function AddApp({ appId = "", onClose }: { appId?: string; onClose: () => void }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const known = useKnownApps();
  const form = useForm({ resolver: zodResolver(z.object({ appId: required })), defaultValues: { appId } });
  return (
    <FormDialog
      form={form}
      open
      onOpenChange={(open) => !open && onClose()}
      title={t("addApp.title")}
      description={t("addApp.description")}
      submitLabel={t("addApp.title")}
      done={t("addApp.done")}
      onSubmit={async (v) => {
        const { app } = await api.post<AppSettings>("apps", v);
        // The page of the app needs the list that it is in.
        known.put(app);
        void navigate({ to: "/apps/$app/settings", params: { app: app.appId } });
      }}
    >
      <FormField control={form.control} name="appId" label={t("appSettings.id")} description={t("addApp.idHint")}>
        {(field) => <Input {...field} autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" />}
      </FormField>
    </FormDialog>
  );
}

// AddAppButton is for whoever may add an app.
export function AddAppButton({ appId, ...button }: { appId?: string } & Pick<ComponentProps<typeof Button>, "size" | "variant" | "className">) {
  const { t } = useTranslation();
  const [adding, setAdding] = useState(false);
  if (!useSession().me.settings) return null;
  return (
    <>
      <Button {...button} onClick={() => setAdding(true)}><Plus />{t("addApp.title")}</Button>
      {adding && <AddApp appId={appId} onClose={() => setAdding(false)} />}
    </>
  );
}
