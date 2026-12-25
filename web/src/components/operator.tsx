import { useTranslation } from "react-i18next";

import { useSession } from "@/context/session";
import { short } from "@/lib/format";

// Operator is who did something in the console, the app's own backend, or
// murmur itself, as it moved the apps out of a configuration file.
// murmur knows operators by their ID at ward; the one who is signed in is
// named.
export function Operator({ id, kind = "user" }: { id: string; kind?: string }) {
  const { t } = useTranslation();
  const { me } = useSession();
  if (kind === "service") return <span title={id}>{t("actors.ACTOR_BACKEND")}</span>;
  if (kind === "system") return <span>{t(id === "import" ? "audit.import" : "audit.system")}</span>;
  if (id === me.id) return <span title={id}>{t("audit.you", { name: me.name || short(id) })}</span>;
  return (
    <span title={id} className="font-mono text-[13px] whitespace-nowrap">
      {short(id)}
    </span>
  );
}
