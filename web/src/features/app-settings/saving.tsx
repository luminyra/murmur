import { ConfirmDialog } from "@luminyra/console/confirm-dialog";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { useAction } from "@luminyra/console/lib/use-action";
import { Button } from "@luminyra/console/ui/button";
import { Spinner } from "@luminyra/console/ui/spinner";
import { type FetchQueryOptions, type QueryKey, useQueryClient } from "@tanstack/react-query";
import { TriangleAlert, Users } from "lucide-react";
import { type ReactNode, type RefObject, useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { Raw } from "@/components/raw";
import { useUnsaved } from "@/components/unsaved";
import type { Draft, Saved } from "@/hooks/use-draft";
import { ApiError } from "@/lib/api";

const changedError = (e: unknown) => e instanceof ApiError && e.code === "MURMUR_SETTINGS_CHANGED";

// useSave saves a draft. What it does to users is asked first, by ask, which
// says it. read is what is saved now, for when somebody else was faster.
export function useSave<T, R, K extends QueryKey>({ draft, send, savedOf, read, ask, done }: { draft: Draft<T>; send: (value: T, revision: string) => Promise<R>; savedOf: (r: R) => Saved<T>; read: FetchQueryOptions<R, Error, R, K>; ask?: (value: T) => string[]; done?: string }) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [asked, setAsked] = useState<string[] | null>(null);
  const save = useAction({
    mutationFn: async () => {
      const sent = draft.value;
      const next = await send(sent, draft.revision);
      client.setQueryData<R>(read.queryKey as QueryKey, next);
      draft.done(savedOf(next), sent);
    },
    meta: { inline: true },
    onSuccess: () => toast.success(done ?? t("common.saved")),
  });
  // What there is now is read again, to go on from.
  const again = useAction({
    mutationFn: async (keep: boolean) => {
      const next = savedOf(await client.fetchQuery({ ...read, staleTime: 0 }));
      if (keep) draft.keep(next);
      else draft.take(next);
      save.reset();
    },
    meta: { inline: true, invalidates: false },
  });
  useUnsaved(draft.dirty);
  const lines = () => ask?.(draft.value) ?? [];
  return {
    pending: save.isPending,
    // error is what the form has to say of a refusal, less that somebody else
    // was faster, for which there is changed.
    error: changedError(save.error) ? null : save.error,
    changed: draft.clash || changedError(save.error),
    again,
    submit: () => (lines().length ? setAsked(lines()) : save.mutate()),
    discard: () => {
      draft.reset();
      save.reset();
    },
    asked,
    confirm: () => save.mutate(),
    unask: () => setAsked(null),
  };
}

export type Save = Pick<ReturnType<typeof useSave>, "pending" | "error" | "changed" | "again" | "submit" | "discard" | "asked" | "confirm" | "unask">;

// SaveBar is under a form: what went wrong, what somebody else changed, and,
// once something was typed, the buttons.
export function SaveBar({ save, dirty, label, always, error = save.error, children }: { save: Save; dirty: boolean; label?: string; always?: boolean; error?: Error | null; children?: ReactNode }) {
  const { t } = useTranslation();
  return (
    <>
      {save.changed ? <Changed save={save} /> : <ErrorAlert error={error} />}
      {(dirty || always || children) && (
        <div className="flex flex-wrap items-center gap-2">
          {(dirty || always) && (
            <Button type="submit" disabled={save.pending || save.changed}>
              {save.pending && <Spinner />}
              {label ?? t("common.save")}
            </Button>
          )}
          {dirty && <Button type="button" variant="ghost" onClick={save.discard}>{t("common.discard")}</Button>}
          {children}
        </div>
      )}
      {save.asked && (
        <ConfirmDialog
          open
          onOpenChange={(open) => !open && save.unask()}
          title={t("appSettings.askTitle")}
          description={save.asked.join(" ")}
          confirmLabel={t("common.save")}
          done={null}
          onConfirm={async () => save.confirm()}
        />
      )}
    </>
  );
}

// Changed says that somebody else saved meanwhile. What was typed is still
// there.
function Changed({ save }: { save: Save }) {
  const { t } = useTranslation();
  const { mutate, isPending, error } = save.again;
  return (
    <div role="alert" className="flex gap-3 rounded-xl border border-warning/50 bg-warning/10 px-4 py-3 text-sm">
      <Users className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden="true" />
      <div className="flex min-w-0 flex-col items-start gap-2.5">
        <p className="text-pretty">
          <strong className="font-medium">{t("changed.title")}</strong> <span className="text-muted-foreground">{t("changed.description")}</span>
        </p>
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" variant="outline" disabled={isPending} onClick={() => mutate(false)}>{t("changed.load")}</Button>
          <Button type="button" size="sm" variant="ghost" disabled={isPending} onClick={() => mutate(true)}>{t("changed.keep")}</Button>
        </div>
        <ErrorAlert error={error} />
      </div>
    </div>
  );
}

// Unusable says that murmur has something stored that it cannot use, and what
// that means until it is saved again.
export function Unusable({ title, problem, action, children }: { title: string; problem: string; action?: ReactNode; children: ReactNode }) {
  const id = useId();
  return (
    <aside aria-labelledby={id} className="flex gap-3 rounded-xl border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm">
      <TriangleAlert className="mt-0.5 size-4 shrink-0 text-destructive" aria-hidden="true" />
      <div className="flex min-w-0 flex-1 flex-col items-start gap-2 text-pretty">
        <div>
          <strong id={id} className="font-medium">{title}</strong> <span className="text-muted-foreground">{children}</span>
        </div>
        <Raw>{problem}</Raw>
        {action}
      </div>
    </aside>
  );
}

// toMistake moves the focus to the first field of a form that is wrong, once it
// is marked so.
export const toMistake = (form: RefObject<HTMLElement | null>) => requestAnimationFrame(() => form.current?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus());
