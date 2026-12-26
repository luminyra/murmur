import { Link } from "@tanstack/react-router";
import { cn } from "cn";
import { EyeOff, FlagOff, Info, PowerOff } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Raw } from "@/components/raw";
import { useSession } from "@/context/session";
import { useApp } from "@/hooks/use-apps";

// inText is a link within a sentence, which its color alone would not tell.
const inText = "rounded-sm text-brand-ink underline underline-offset-4 outline-ring focus-visible:outline-2";

// ReportedOnly says that operators read the text of what was reported alone,
// where murmur is set so.
export function ReportedOnly({ className }: { className?: string }) {
  const { t } = useTranslation();
  if (!useSession().me.reportedOnly) return null;
  return (
    <p className={cn("mb-5 flex items-start gap-2 text-sm text-pretty text-muted-foreground", className)}>
      <EyeOff className="mt-0.75 size-4 shrink-0" aria-hidden="true" />
      {t("reportedOnly")}
    </p>
  );
}

// ReportsOff says that the users of an app cannot report anything.
export function ReportsOff({ app }: { app: string }) {
  const { t } = useTranslation();
  const { me } = useSession();
  return (
    <aside aria-labelledby="reports-off" className="mb-5 flex items-start gap-3 rounded-xl border border-warning/50 bg-warning/10 px-4 py-3 text-sm sm:px-5">
      <FlagOff className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden="true" />
      <p className="text-pretty">
        <strong id="reports-off" className="font-medium">{t("cases.off")}</strong>
        <span className="text-muted-foreground"> {t(me.settings ? "cases.offTurnOn" : "cases.offHint")}</span>{" "}
        <Link to="/apps/$app/settings" params={{ app }} className={inText}>{t("standing.toSettings")}</Link>
      </p>
    </aside>
  );
}

// Standing says that murmur does not serve an app now, or not as it is set up.
export function Standing({ app }: { app: string }) {
  const { t } = useTranslation();
  const { enabled, problem, stopped } = useApp(app);
  if (enabled && !problem) return null;
  return (
    <aside aria-labelledby="standing" className="mb-5 flex items-start gap-3 rounded-xl border border-warning/50 bg-warning/10 px-4 py-3 text-sm sm:px-5">
      <PowerOff className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden="true" />
      <div className="flex min-w-0 flex-col gap-1 text-pretty">
        <p>
          <strong id="standing" className="font-medium">{t(!enabled ? "standing.off" : stopped ? "standing.stopped" : "standing.problem")}</strong>
          <span className="text-muted-foreground"> {t(!enabled ? "standing.offHint" : stopped ? "standing.stoppedHint" : "standing.problemHint")}</span>{" "}
          <Link to="/apps/$app/settings" params={{ app }} className={inText}>{t("standing.toSettings")}</Link>
        </p>
        {problem && <Raw>{problem}</Raw>}
      </div>
    </aside>
  );
}

// Notice says what is out of the ordinary with the thing on a page.
export function Notice({ label, children }: { label: string; children: ReactNode }) {
  return (
    <aside aria-label={label} className="mb-5 flex items-start gap-3 rounded-xl border bg-muted/50 px-4 py-3 text-sm sm:px-5">
      <Info className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div className="flex min-w-0 flex-col gap-1.5 text-pretty [overflow-wrap:anywhere]">{children}</div>
    </aside>
  );
}
