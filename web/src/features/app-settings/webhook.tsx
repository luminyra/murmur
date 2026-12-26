import { StatusPill } from "@luminyra/console/cells";
import { CheckList } from "@luminyra/console/check-list";
import { ConfirmDialog } from "@luminyra/console/confirm-dialog";
import { CopyButton } from "@luminyra/console/copy-button";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { useAction } from "@luminyra/console/lib/use-action";
import { Row } from "@luminyra/console/section";
import { Segmented } from "@luminyra/console/segmented";
import { Button } from "@luminyra/console/ui/button";
import { Field, FieldDescription, FieldError, FieldLabel } from "@luminyra/console/ui/field";
import { Input } from "@luminyra/console/ui/input";
import { Skeleton } from "@luminyra/console/ui/skeleton";
import { When } from "@luminyra/console/when";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, RefreshCw } from "lucide-react";
import { useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { useSession } from "@/context/session";
import { useDraft } from "@/hooks/use-draft";
import { api, ApiError, type AppSettings, pathOf, type WebhookSettings } from "@/lib/api";
import { webhookQuery } from "@/lib/queries";
import { eventsOf, eventTypes, keeping, lost, mistakes, risks, type SecretName, secretNames, signingSecret, webhookDraft, type WebhookDraft, webhookOf, withEvents, withSecret } from "@/lib/webhook";

import { SaveBar, toMistake, Unusable, useSave } from "./saving";

// Webhook is where the app hears of what happens in it.
export function Webhook({ of: { app } }: { of: AppSettings }) {
  const { t } = useTranslation();
  const q = useQuery(webhookQuery(app.appId));
  return (
    <Row title={t("webhook.title")} description={t("webhook.description")}>
      <ErrorAlert error={q.data ? null : q.error} />
      {q.isPending && <Skeleton className="h-40 rounded-xl" role="status" aria-label={t("common.loading")} />}
      {q.data && <Shown id={app.appId} saved={q.data} />}
    </Row>
  );
}

function Shown({ id, saved }: { id: string; saved: WebhookSettings }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const there = saved.revision !== "0";
  return (
    <div className="flex flex-col gap-5">
      {saved.problem && <Unusable title={t("webhook.problem")} problem={saved.problem}>{t(lost(saved) ? "webhook.problemSecrets" : "webhook.problemHint")}</Unusable>}
      {there ? <Standing id={id} saved={saved} /> : <p className="text-sm text-muted-foreground">{t("webhook.absent")}</p>}
      {me.settings ? <Form id={id} saved={saved} /> : there && <Told saved={saved} />}
    </div>
  );
}

// Standing is whether it is on, with what turns it off and deletes it.
function Standing({ id, saved: w }: { id: string; saved: WebhookSettings }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const client = useQueryClient();
  const [stopping, setStopping] = useState(false);
  const path = pathOf(id, ["webhook"]);
  // Turning it on or off leaves what is typed below alone.
  const turn = async (enabled: boolean) => client.setQueryData(webhookQuery(id).queryKey, await api.put<WebhookSettings>(path, { revision: w.revision, enabled, settings: w.settings, secrets: {}, keepSecrets: Object.keys(w.secretHints) }));
  const start = useAction({ mutationFn: () => turn(true), onSuccess: () => toast.success(t("webhook.turnedOn")) });
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
      <StatusPill tone={w.problem ? "bad" : w.enabled ? "ok" : "warn"}>{t(w.enabled ? "appSettings.on" : "appSettings.off")}</StatusPill>
      <span className="text-muted-foreground">{t("appSettings.changed")} <When value={w.updateTime ?? undefined} ago /></span>
      {me.settings && (
        <span className="flex flex-wrap items-center gap-2 sm:ml-auto">
          {/* What murmur cannot open cannot stay either. */}
          {!lost(w) && <Button type="button" size="sm" variant="outline" disabled={start.isPending} onClick={() => (w.enabled ? setStopping(true) : start.mutate())}>{t(w.enabled ? "webhook.turnOff" : "webhook.turnOn")}</Button>}
          <ConfirmDialog trigger={<Button type="button" size="sm" variant="quietDanger">{t("webhook.delete")}</Button>} title={t("webhook.deleteTitle")} description={t("webhook.deleteConfirm")} confirmLabel={t("webhook.delete")} done={t("webhook.deleted")} onConfirm={() => api.del(path)} />
        </span>
      )}
      <ConfirmDialog open={stopping} onOpenChange={setStopping} title={t("webhook.turnOffTitle")} description={t("webhook.turnOffConfirm")} confirmLabel={t("webhook.turnOff")} done={t("webhook.turnedOff")} onConfirm={() => turn(false)} />
    </div>
  );
}

// Told is the webhook for whoever may only read.
function Told({ saved: w }: { saved: WebhookSettings }) {
  const { t } = useTranslation();
  const { on, other } = eventsOf(w.settings.events ?? "");
  const all = !w.settings.events;
  return (
    <dl className="grid gap-3 text-sm">
      {secretNames.filter((n) => w.secretHints[n]).map((n) => (
        <div key={n}>
          <dt className="text-muted-foreground">{t(`webhook.${n}`)}</dt>
          <dd className="font-mono text-[13px] break-all">{w.secretHints[n]}</dd>
        </div>
      ))}
      <div>
        <dt className="text-muted-foreground">{t("webhook.events")}</dt>
        <dd>{all ? t("webhook.all") : [...on.map((e) => t(`webhook.types.${e.replace(".", "_") as "post_created"}`)), ...other].join(t("common.comma"))}</dd>
      </div>
    </dl>
  );
}

function Form({ id, saved }: { id: string; saved: WebhookSettings }) {
  const { t } = useTranslation();
  const form = useRef<HTMLFormElement>(null);
  const [tried, setTried] = useState(false);
  const savedOf = (w: WebhookSettings) => ({ value: webhookDraft(w), revision: w.revision });
  const draft = useDraft(savedOf(saved));
  const there = saved.revision !== "0";
  const save = useSave({
    draft,
    savedOf,
    read: webhookQuery(id),
    ask: (v: WebhookDraft) => risks(v, saved).map((r) => t(`webhook.risks.${r}`)),
    // One that is set up for the first time is turned on.
    send: (v: WebhookDraft, revision) => api.put<WebhookSettings>(pathOf(id, ["webhook"]), { revision, enabled: revision === "0" || saved.enabled, ...webhookOf(v) }),
  });
  const { value, set } = draft;
  const wrong = mistakes(value);
  // What murmur found stands beside the field that it is about.
  const refused = save.error instanceof ApiError ? save.error : undefined;
  const said = (name: SecretName | "events") => (tried && wrong[name] ? t(`webhook.mistakes.${wrong[name]}`) : refused?.field === name && draft.dirty ? refused.message : "");
  const placed = [...secretNames, "events"].some((n) => said(n as SecretName));
  return (
    <form
      ref={form}
      noValidate
      autoComplete="off"
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        setTried(true);
        if (Object.keys(wrong).length) toMistake(form);
        else save.submit();
      }}
    >
      {secretNames.map((name) => (
        <Secret key={`${name} ${draft.epoch} ${draft.revision}`} name={name} draft={value} set={set} hint={lost(saved) ? undefined : saved.secretHints[name]} problem={said(name)} />
      ))}
      <Events value={value.events} onChange={(events) => set({ ...value, events })} problem={said("events")} />
      <SaveBar
        save={{ ...save, discard: () => { save.discard(); setTried(false); } }}
        dirty={draft.dirty}
        always={!there || !!saved.problem}
        error={placed ? null : save.error}
        label={there ? undefined : t("webhook.first")}
      />
    </form>
  );
}

// Secret takes the address or a secret that signs, or says that there is one:
// what is saved is never shown again.
function Secret({ name, draft, set, hint, problem }: { name: SecretName; draft: WebhookDraft; set: (d: WebhookDraft) => void; hint?: string; problem: string }) {
  const { t } = useTranslation();
  const id = useId();
  const [replacing, setReplacing] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const label = t(`webhook.${name}`);
  const typed = draft.secrets[name] ?? "";
  const kept = draft.kept.includes(name);
  const optional = name === "previous_secret";
  const signs = name !== "url";
  const put = (v: string) => set(withSecret(draft, name, v));
  return (
    <Field data-invalid={!!problem}>
      <FieldLabel htmlFor={id}>
        {label}
        {optional && <span className="font-normal text-muted-foreground">{t("webhook.optional")}</span>}
      </FieldLabel>
      {hint && !replacing && !typed ? (
        <div className="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border bg-muted/40 px-3 py-1.5 text-sm">
          <KeyRound className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span className="min-w-0 flex-1 break-all">{kept ? t("webhook.saved", { hint }) : t("webhook.removed")}</span>
          {kept ? (
            <span className="-mr-1.5 flex">
              <Button type="button" size="sm" variant="ghost" aria-label={t("webhook.replaceOf", { name: label })} onClick={() => { setReplacing(true); requestAnimationFrame(() => input.current?.focus()); }}>{t("webhook.replace")}</Button>
              {optional && <Button type="button" size="sm" variant="ghost" aria-label={t("webhook.removeOf", { name: label })} onClick={() => set(keeping(draft, name, false))}>{t("common.remove")}</Button>}
            </span>
          ) : (
            <Button type="button" size="sm" variant="ghost" onClick={() => set(keeping(draft, name, true))}>{t("webhook.restore")}</Button>
          )}
        </div>
      ) : (
        <>
          <Input ref={input} id={id} value={typed} spellCheck={false} autoComplete="off" autoCapitalize="none" autoCorrect="off" className={signs ? "font-mono" : undefined} placeholder={signs ? "whsec_…" : "https://api.example.com/hooks/murmur"} aria-invalid={!!problem} aria-describedby={problem ? `${id}-error ${id}-hint` : `${id}-hint`} onChange={(e) => put(e.target.value)} />
          <div className="flex flex-wrap items-center gap-2 empty:hidden">
            {name === "secret" && <Button type="button" size="sm" variant="outline" onClick={() => put(signingSecret())}><RefreshCw />{t("webhook.generate")}</Button>}
            {name === "secret" && typed && <CopyButton value={typed} />}
            {hint && kept && <Button type="button" size="sm" variant="ghost" onClick={() => { put(""); setReplacing(false); }}>{t("webhook.keep")}</Button>}
          </div>
        </>
      )}
      {problem && <FieldError id={`${id}-error`}>{problem}</FieldError>}
      <FieldDescription id={`${id}-hint`}>{t(`webhook.hints.${name}`)}</FieldDescription>
    </Field>
  );
}

// Events picks what the app hears of: everything, also what later versions of
// murmur tell, or some of it.
function Events({ value, onChange, problem }: { value: string | null; onChange: (v: string | null) => void; problem: string }) {
  const { t } = useTranslation();
  const { on, other } = eventsOf(value ?? "");
  const label = t("webhook.events");
  return (
    <Field data-invalid={!!problem}>
      <span className="text-sm font-medium">{label}</span>
      <Segmented label={label} className="w-fit!" value={value === null ? "all" : "some"} onChange={(v) => onChange(v === "all" ? null : eventTypes.join(", "))} items={[{ value: "all", label: t("webhook.all") }, { value: "some", label: t("webhook.some") }]} />
      {value === null ? <FieldDescription>{t("webhook.allHint")}</FieldDescription> : <CheckList value={on} onChange={(v) => onChange(withEvents(value, v))} items={eventTypes.map((e) => ({ value: e, label: t(`webhook.types.${e.replace(".", "_") as "post_created"}`), hint: e }))} />}
      {value !== null && other.length > 0 && <FieldDescription>{t("webhook.others", { names: other.join(t("common.comma")) })}</FieldDescription>}
      {problem && <FieldError>{problem}</FieldError>}
    </Field>
  );
}
