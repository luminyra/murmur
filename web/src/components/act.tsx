import { zodResolver } from "@hookform/resolvers/zod";
import { FormDialog } from "@luminyra/console/form-dialog";
import { FormField } from "@luminyra/console/form-field";
import { Button } from "@luminyra/console/ui/button";
import { Textarea } from "@luminyra/console/ui/textarea";
import { cn } from "cn";
import { BellRing, EyeOff, Flag, History, type LucideIcon, MessagesSquare, Trash2 } from "lucide-react";
import { type ReactElement, useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";

import { subjectOf } from "@/components/excerpt";
import { useChanges } from "@/hooks/use-changes";
import type { Case, Comment, Post } from "@/lib/api";
import { int } from "@/lib/format";
import { note, reason } from "@/lib/schemas";

interface Effect {
  icon: LucideIcon;
  text: string;
  // bad marks what cannot be undone.
  bad?: boolean;
}

// ActDialog does one thing for a reason: it says what will happen before it
// does, and its button is named after it.
function ActDialog({ trigger, title, effects, confirm, done, destructive, optional, example, onSubmit }: { trigger: ReactElement; title: string; effects: Effect[]; confirm: string; done: string; destructive?: boolean; optional?: boolean; example: string; onSubmit: (reason: string) => Promise<unknown> }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const form = useForm({ resolver: zodResolver(z.object({ reason: optional ? note : reason })), defaultValues: { reason: "" } });
  return (
    <FormDialog
      form={form}
      trigger={trigger}
      open={open}
      onOpenChange={(next) => {
        if (next) form.reset();
        setOpen(next);
      }}
      title={title}
      submitLabel={confirm}
      done={done}
      destructive={destructive}
      onSubmit={(v) => onSubmit(v.reason)}
    >
      <ul className="flex flex-col gap-2.5 rounded-xl bg-muted p-4 text-sm">
        {effects.map(({ icon: Icon, text, bad }) => (
          <li key={text} className="flex items-start gap-3">
            <Icon className={cn("mt-0.5 size-4 shrink-0", bad ? "text-destructive" : "text-muted-foreground")} aria-hidden="true" />
            <span className="min-w-0 text-pretty">{text}</span>
          </li>
        ))}
      </ul>
      <FormField control={form.control} name="reason" label={t(optional ? "act.reasonOptional" : "common.reason")} description={t("act.reasonHint")}>
        {(field) => <Textarea {...field} rows={3} maxLength={500} placeholder={example} />}
      </FormField>
    </FormDialog>
  );
}

// useEffects says what taking a post or a comment down does.
function useEffects() {
  const { t } = useTranslation();
  return ({ comment, live, comments = 0, reports }: { comment: boolean; live: boolean; comments?: number; reports: number }): Effect[] => [
    ...(live
      ? [
          { icon: Trash2, bad: true, text: t(comment ? "act.commentGoes" : "act.postGoes") },
          ...(comment ? [{ icon: MessagesSquare, text: t("act.repliesStay") }] : comments > 0 ? [{ icon: MessagesSquare, bad: true, text: t("act.commentsGo", { count: comments }) }] : []),
        ]
      : [{ icon: EyeOff, text: t("act.alreadyGone") }]),
    ...(reports > 0 ? [{ icon: Flag, text: t("act.reportsClose", { count: reports }) }] : []),
    { icon: BellRing, text: t("act.appHears") },
  ];
}

// TakeDown takes a post or a comment down.
export function TakeDown({ app, of: x, size }: { app: string; of: Post | Comment; size?: "sm" }) {
  const { t } = useTranslation();
  const { takeDown } = useChanges(app);
  const effects = useEffects();
  const comment = subjectOf(x) === "SUBJECT_COMMENT";
  return (
    <ActDialog
      trigger={
        size ? (
          <Button variant="ghost" size="icon-sm" aria-label={t("act.takeDownComment")} title={t("act.takeDownComment")} className="text-muted-foreground hover:text-destructive"><Trash2 /></Button>
        ) : (
          <Button variant="destructive"><Trash2 data-icon="inline-start" />{t("act.takeDown")}</Button>
        )
      }
      title={t(comment ? "act.takeDownComment" : "act.takeDownPost")}
      effects={effects({ comment, live: true, comments: "commentCount" in x ? int(x.commentCount) : 0, reports: int(x.openReportCount) })}
      confirm={t("act.takeDown")}
      done={t("act.takenDown")}
      destructive
      example={t("act.example")}
      onSubmit={(reason) => takeDown(x, reason)}
    />
  );
}

// Settle ends an open case, either way.
export function Settle({ app, of: c }: { app: string; of: Case }) {
  const { t } = useTranslation();
  const { settle } = useChanges(app);
  const effects = useEffects();
  const comment = c.subject === "SUBJECT_COMMENT";
  const live = c.subjectState === "STATE_LIVE";
  const reports = int(c.reportCount);
  return (
    <>
      <ActDialog
        trigger={<Button variant="outline">{t("act.dismiss")}</Button>}
        title={t("act.dismissTitle")}
        effects={[
          { icon: Flag, text: t("act.reportsClose", { count: reports }) },
          { icon: EyeOff, text: t(!live ? "act.dismissGone" : comment ? "act.commentStays" : "act.postStays") },
          { icon: History, text: t("act.maybeAgain") },
          { icon: BellRing, text: t("act.appHears") },
        ]}
        confirm={t("act.dismiss")}
        done={t("act.dismissed")}
        optional
        example={t("act.dismissExample")}
        onSubmit={(reason) => settle(c, "RESOLUTION_DISMISSED", reason)}
      />
      <ActDialog
        trigger={<Button variant="destructive"><Trash2 data-icon="inline-start" />{t(live ? "act.takeDown" : "act.uphold")}</Button>}
        title={t(!live ? "act.upholdTitle" : comment ? "act.takeDownComment" : "act.takeDownPost")}
        effects={effects({ comment, live, reports })}
        confirm={t(live ? "act.takeDown" : "act.uphold")}
        done={t(live ? "act.takenDown" : "act.upheld")}
        destructive={live}
        example={t("act.example")}
        onSubmit={(reason) => settle(c, "RESOLUTION_TAKEN_DOWN", reason)}
      />
    </>
  );
}
