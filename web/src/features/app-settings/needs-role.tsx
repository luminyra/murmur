import { Lock } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useSession } from "@/context/session";

// NeedsRole says to whoever may only read these pages which role they lack.
export function NeedsRole() {
  const { t } = useTranslation();
  if (useSession().me.settings) return null;
  return (
    <p className="flex items-start gap-2 text-sm text-pretty text-muted-foreground">
      <Lock className="mt-0.75 size-4 shrink-0" aria-hidden="true" />
      {t("appSettings.readOnly")}
    </p>
  );
}
