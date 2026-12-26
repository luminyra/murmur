import { TagInput } from "@luminyra/console/tag-input";
import { Badge } from "@luminyra/console/ui/badge";
import { Button } from "@luminyra/console/ui/button";
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from "@luminyra/console/ui/field";
import { Input } from "@luminyra/console/ui/input";
import { Switch } from "@luminyra/console/ui/switch";
import { ChevronDown, ChevronUp, Plus, Trash2 } from "lucide-react";
import { useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useWords } from "@/hooks/use-words";
import type { AppSettings, ReactionKind } from "@/lib/api";
import { codeName, goodPath, maxReactions, maxReportKinds, moved, turned } from "@/lib/rules";

import { Group } from "./group";

// Reactions are what users may answer a post with by one press.
export function Reactions({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  const words = useWords();
  const before = s.rules.reactions;
  const ask = (now: ReactionKind[]) => {
    const names = (list: string[]) => list.map(words.reaction).join(t("common.comma"));
    const { gone, opened, hidden } = turned(before, now);
    return [gone.length && t("reactionRules.gone", { names: names(gone) }), opened.length && t("reactionRules.opened", { names: names(opened) }), hidden.length && t("reactionRules.hidden", { names: names(hidden) })].filter((x) => !!x) as string[];
  };
  return (
    <Group of={s} title={t("reactionRules.title")} description={t("reactionRules.description", { max: maxReactions })} read={(r) => r.reactions} write={(reactions) => ({ reactions })} ask={ask}>
      {({ value, set, readOnly }) => <ReactionList value={value} onChange={set} readOnly={readOnly} />}
    </Group>
  );
}

function ReactionList({ value, onChange, readOnly }: { value: ReactionKind[]; onChange: (v: ReactionKind[]) => void; readOnly: boolean }) {
  const { t } = useTranslation();
  const words = useWords();
  const list = useRef<HTMLUListElement>(null);
  // The buttons move along with a reaction, and so does the focus.
  const move = (i: number, by: 1 | -1) => {
    onChange(moved(value, i, by));
    requestAnimationFrame(() => {
      const [up, down] = list.current?.children[i + by]?.querySelectorAll<HTMLButtonElement>("[data-move]") ?? [];
      (by < 0 ? (up.disabled ? down : up) : down.disabled ? up : down)?.focus();
    });
  };
  return (
    <>
      {value.length === 0 && <p className="text-sm text-muted-foreground">{t("reactionRules.none")}</p>}
      <ul ref={list} className="divide-y rounded-xl border empty:hidden">
        {value.map((r, i) => {
          const name = words.reaction(r.name);
          return (
            <li key={r.name} className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 py-1.5 pr-1.5 pl-3 text-sm">
              <span className="flex min-w-0 flex-1 basis-32 flex-col leading-snug">
                <span className="font-medium break-words">{name}</span>
                {name !== r.name && <span className="font-mono text-xs break-all text-muted-foreground">{r.name}</span>}
              </span>
              {readOnly ? (
                <span className="pr-1.5 text-xs text-muted-foreground">{t(r.private ? "reactionRules.private" : "reactionRules.public")}</span>
              ) : (
                <span className="flex items-center gap-3">
                  <label className="flex items-center gap-2 text-xs text-muted-foreground">
                    {t("reactionRules.private")}
                    <Switch size="sm" aria-label={t("reactionRules.privateOf", { name })} checked={r.private} onCheckedChange={(on) => onChange(value.map((x) => (x.name === r.name ? { ...x, private: on } : x)))} />
                  </label>
                  <span className="flex">
                    <Button data-move type="button" size="icon-sm" variant="ghost" disabled={i === 0} aria-label={t("reactionRules.up", { name })} title={t("reactionRules.up", { name })} onClick={() => move(i, -1)}><ChevronUp /></Button>
                    <Button data-move type="button" size="icon-sm" variant="ghost" disabled={i === value.length - 1} aria-label={t("reactionRules.down", { name })} title={t("reactionRules.down", { name })} onClick={() => move(i, 1)}><ChevronDown /></Button>
                    <Button type="button" size="icon-sm" variant="quietDanger" aria-label={t("reactionRules.remove", { name })} title={t("reactionRules.remove", { name })} onClick={() => onChange(value.filter((x) => x.name !== r.name))}><Trash2 /></Button>
                  </span>
                </span>
              )}
            </li>
          );
        })}
      </ul>
      {!readOnly && (value.length < maxReactions ? <NewReaction taken={value} onAdd={(name) => onChange([...value, { name, private: false }])} /> : <p className="text-sm text-muted-foreground">{t("reactionRules.full", { max: maxReactions })}</p>)}
    </>
  );
}

function NewReaction({ taken, onAdd }: { taken: ReactionKind[]; onAdd: (name: string) => void }) {
  const { t } = useTranslation();
  const id = useId();
  const [name, setName] = useState("");
  const [bad, setBad] = useState("");
  const add = () => {
    const next = name.trim();
    if (!codeName.test(next)) return setBad(t("invalid.codeName"));
    if (taken.some((r) => r.name === next)) return setBad(t("reactionRules.twice"));
    onAdd(next);
    setName("");
  };
  return (
    <Field data-invalid={!!bad}>
      <FieldLabel htmlFor={id}>{t("reactionRules.new")}</FieldLabel>
      <div className="flex gap-2">
        <Input id={id} value={name} placeholder="like" spellCheck={false} autoComplete="off" autoCapitalize="none" aria-invalid={!!bad} aria-describedby={bad ? `${id}-error ${id}-hint` : `${id}-hint`} onChange={(e) => { setName(e.target.value); setBad(""); }} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); add(); } }} />
        <Button type="button" variant="outline" onClick={add}><Plus />{t("common.add")}</Button>
      </div>
      {bad && <FieldError id={`${id}-error`}>{bad}</FieldError>}
      <FieldDescription id={`${id}-hint`}>{t("reactionRules.newHint")}</FieldDescription>
    </Field>
  );
}

// The reasons to report that the console has words for in both languages.
const usualKinds = ["spam", "abuse", "harassment", "hate", "violence", "sexual", "illegal", "fraud", "misinformation", "privacy", "copyright", "self_harm", "spoiler", "other"];

// Reporting is whether users report posts and comments, and for what.
export function Reporting({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  const words = useWords();
  const id = useId();
  const mistake = ({ on, kinds }: { on: boolean; kinds: string[] }) => {
    const bad = kinds.filter((k) => !codeName.test(k));
    if (bad.length) return t("reportRules.bad", { names: bad.join(t("common.comma")) });
    if (kinds.length > maxReportKinds) return t("reportRules.tooMany", { max: maxReportKinds });
    return on && !kinds.length ? t("reportRules.required") : "";
  };
  return (
    <Group of={s} title={t("reportRules.title")} description={t("reportRules.description")} read={(r) => ({ on: r.reportsEnabled, kinds: r.reportKinds })} write={({ on, kinds }) => ({ reportsEnabled: on, reportKinds: kinds })} wrong={(v) => !!mistake(v)}>
      {({ value, set, tried, readOnly }) => {
        const bad = tried || value.kinds.length > 0 ? mistake(value) : "";
        return (
          <>
            <Toggle label={t("reportRules.on")} hint={t("reportRules.onHint")} checked={value.on} readOnly={readOnly} onChange={(on) => set({ ...value, on })} />
            <Field data-invalid={!!bad}>
              {readOnly ? <span className="text-sm font-medium">{t("reportRules.kinds")}</span> : <FieldLabel htmlFor={id}>{t("reportRules.kinds")}</FieldLabel>}
              {readOnly ? (
                <span className="flex flex-wrap gap-1.5 text-sm text-muted-foreground">{value.kinds.length ? value.kinds.map((k) => <Badge key={k} variant="secondary">{words.kind(k)}</Badge>) : t("reportRules.none")}</span>
              ) : (
                <TagInput id={id} value={value.kinds} onChange={(kinds) => set({ ...value, kinds })} show={words.kind} placeholder="spam" suggestions={usualKinds.map((k) => ({ value: k, label: words.kind(k) }))} aria-invalid={!!bad} aria-describedby={bad ? `${id}-error ${id}-hint` : `${id}-hint`} />
              )}
              {bad && <FieldError id={`${id}-error`}>{bad}</FieldError>}
              <FieldDescription id={`${id}-hint`}>{t("reportRules.kindsHint")}</FieldDescription>
            </Field>
          </>
        );
      }}
    </Group>
  );
}

// Taking is who may do what in the app, besides its users.
export function Taking({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  return (
    <Group of={s} title={t("takingPart.title")} description={t("takingPart.description")} read={({ machines, userSubscriptions }) => ({ machines, userSubscriptions })} write={(v) => v}>
      {({ value, set, readOnly }) => (
        <>
          <Toggle label={t("takingPart.machines")} hint={t("takingPart.machinesHint")} checked={value.machines} readOnly={readOnly} onChange={(machines) => set({ ...value, machines })} />
          <Toggle label={t("takingPart.subscriptions")} hint={t("takingPart.subscriptionsHint")} checked={value.userSubscriptions} readOnly={readOnly} onChange={(userSubscriptions) => set({ ...value, userSubscriptions })} />
        </>
      )}
    </Group>
  );
}

// Files is where in the app's storage users may have the files of their posts.
export function Files({ of: s }: { of: AppSettings }) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <Group of={s} title={t("filePath.title")} description={t("filePath.description")} read={(r) => r.attachmentPrefix} write={(attachmentPrefix) => ({ attachmentPrefix })} wrong={(v) => !goodPath(v)}>
      {({ value, set, readOnly }) => {
        const bad = !goodPath(value);
        return (
          <Field data-invalid={bad}>
            {readOnly ? <span className="text-sm font-medium">{t("filePath.label")}</span> : <FieldLabel htmlFor={id}>{t("filePath.label")}</FieldLabel>}
            {readOnly ? <span className={value ? "font-mono text-sm break-all" : "text-sm text-muted-foreground"}>{value || t("filePath.any")}</span> : <Input id={id} value={value} placeholder="{author}/" className="font-mono" spellCheck={false} autoComplete="off" autoCapitalize="none" aria-invalid={bad} aria-describedby={bad ? `${id}-error ${id}-hint` : `${id}-hint`} onChange={(e) => set(e.target.value)} />}
            {bad && <FieldError id={`${id}-error`}>{t("invalid.filePath")}</FieldError>}
            <FieldDescription id={`${id}-hint`}>{!value ? t("filePath.anyHint") : t("filePath.example", { path: `${value.replaceAll("{author}", "7f3a…")}photo.jpg` })}</FieldDescription>
          </Field>
        );
      }}
    </Group>
  );
}

function Toggle({ label, hint, checked, readOnly, onChange }: { label: string; hint: string; checked: boolean; readOnly: boolean; onChange: (on: boolean) => void }) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <Field orientation="horizontal" className="justify-between gap-4">
      <FieldContent>
        {readOnly ? <span className="text-sm font-medium">{label}</span> : <FieldLabel htmlFor={id}>{label}</FieldLabel>}
        <FieldDescription id={`${id}-hint`}>{hint}</FieldDescription>
      </FieldContent>
      {readOnly ? <span className="text-sm whitespace-nowrap">{t(checked ? "appSettings.yes" : "appSettings.no")}</span> : <Switch id={id} aria-describedby={`${id}-hint`} checked={checked} onCheckedChange={onChange} />}
    </Field>
  );
}
