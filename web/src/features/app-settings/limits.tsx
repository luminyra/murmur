import { SelectDropdown } from "@luminyra/console/select-dropdown";
import { FieldError } from "@luminyra/console/ui/field";
import { Input } from "@luminyra/console/ui/input";
import { Switch } from "@luminyra/console/ui/switch";
import { type ReactNode, useId } from "react";
import { useTranslation } from "react-i18next";

import type { AppSettings } from "@/lib/api";
import { count, duration, type Unit, units } from "@/lib/format";
import { badLimit, type LimitDraft, limitNames, type LimitName, limitsDraft, limitsOf } from "@/lib/rules";

import { Group } from "./group";

// Limits are how often one user may do what.
export function Limits({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  // A limit of something that users do not do now.
  const idle: Partial<Record<LimitName, string>> = {
    ...(!s.rules.reportsEnabled && { reports: t("limitRules.noReports") }),
    ...(!s.rules.userSubscriptions && { subscriptions: t("limitRules.noSubscriptions") }),
    ...(!s.rules.reactions.length && { reactions: t("limitRules.noReactions") }),
  };
  return (
    <Group of={s} title={t("limitRules.title")} description={t("limitRules.description")} read={(r) => limitsDraft(r.limits)} write={(v, r) => ({ limits: limitsOf(v, r.limits) })} wrong={(v) => limitNames.some((n) => badLimit(v[n]))}>
      {({ value, set, readOnly }) => (
        <ul className="divide-y rounded-xl border">
          {limitNames.map((n) => (
            <Limit key={n} name={t(`limitRules.${n}`)} note={idle[n]} value={value[n]} readOnly={readOnly} onChange={(change) => set({ ...value, [n]: { ...value[n], ...change } })} />
          ))}
        </ul>
      )}
    </Group>
  );
}

function Limit({ name, note, value: l, readOnly, onChange }: { name: string; note?: string; value: LimitDraft; readOnly: boolean; onChange: (change: Partial<LimitDraft>) => void }) {
  const { t } = useTranslation();
  const id = useId();
  const bad = badLimit(l);
  const field = (part: "max" | "every") => ({ "aria-invalid": bad === part || (part === "every" && bad === "tooLong"), "aria-describedby": bad ? id : undefined, inputMode: "numeric" as const, autoComplete: "off" });
  const said = !l.on ? t("limitRules.none") : bad ? "" : t("limitRules.said", { max: count(Number(l.max)), time: duration(Number(l.every) * units[l.unit]) });
  return (
    <li className="flex flex-col gap-3 px-3 py-3 text-sm">
      <div className="flex items-center justify-between gap-3">
        <span className="flex min-w-0 flex-col leading-snug">
          <span className="font-medium">{name}</span>
          <span className="text-xs text-pretty text-muted-foreground">{[said, note].filter(Boolean).join(t("limitRules.joint"))}</span>
        </span>
        {!readOnly && <Switch aria-label={t("limitRules.on", { name })} checked={l.on} onCheckedChange={(on) => onChange({ on })} />}
      </div>
      {l.on && !readOnly && (
        <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.2fr)] items-end gap-2">
          <Labelled text={t("limitRules.most")}>
            <Input aria-label={`${name}: ${t("limitRules.most")}`} {...field("max")} value={l.max} onChange={(e) => onChange({ max: e.target.value })} />
          </Labelled>
          <Labelled text={t("limitRules.within")}>
            <Input aria-label={`${name}: ${t("limitRules.within")}`} {...field("every")} value={l.every} onChange={(e) => onChange({ every: e.target.value })} />
          </Labelled>
          <SelectDropdown aria-label={`${name}: ${t("limitRules.unit")}`} value={l.unit} onChange={(unit) => onChange({ unit: unit as Unit })} items={(["second", "minute", "hour", "day"] as const).map((u) => ({ value: u, label: t(`limitRules.units.${u}`) }))} />
        </div>
      )}
      {bad && <FieldError id={id}>{t(`limitRules.bad.${bad}`)}</FieldError>}
    </li>
  );
}

function Labelled({ text, children }: { text: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <span className="text-xs text-muted-foreground" aria-hidden="true">{text}</span>
      {children}
    </div>
  );
}
