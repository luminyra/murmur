import { Link } from "@tanstack/react-router";
import { EyeOff, Lock, Trash2 } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { SubjectTile } from "@/components/marks";
import { useWords } from "@/hooks/use-words";
import type { Case, Comment, Post, Subject, Withheld } from "@/lib/api";

const icons: Partial<Record<Withheld, typeof Lock>> = { WITHHELD_NOT_REPORTED: EyeOff, WITHHELD_DELETED: Trash2 };

// Unsaid says why there is no text to read.
export function Unsaid({ why }: { why: Withheld }) {
  const words = useWords();
  const Icon = icons[why] ?? Lock;
  return (
    <span className="inline-flex items-start gap-1.5 text-muted-foreground">
      <Icon className="mt-0.75 size-3.5 shrink-0" aria-hidden="true" />
      <span>{words.withheld(why)}</span>
    </span>
  );
}

// Excerpt is the start of what somebody wrote, why it is left out, or, of a
// post without a text, what it has in place of one.
export function Excerpt({ of: x }: { of: Post | Comment | Case }) {
  const { t } = useTranslation();
  if (x.withheld !== "WITHHELD_UNSPECIFIED") return <Unsaid why={x.withheld} />;
  const text = "content" in x ? x.content.text : x.text;
  if (text) return <>{text}{x.textCut && "…"}</>;
  const files = "content" in x ? x.content.attachments.length : 0;
  return <span className="text-muted-foreground">{files ? t("posts.onlyFiles", { count: files }) : t("posts.noText")}</span>;
}

export const subjectOf = (x: Post | Comment | Case): Subject => ("subject" in x ? x.subject : "postId" in x ? "SUBJECT_COMMENT" : "SUBJECT_POST");

// Written is a post, a comment or a case in a list, leading to its page: its
// mark, two lines of its text, and sub under them.
export function Written({ app, of: x, sub }: { app: string; of: Post | Comment | Case; sub?: ReactNode }) {
  const to = "subject" in x ? "/apps/$app/reports/$case" : "postId" in x ? "/apps/$app/comments/$comment" : "/apps/$app/posts/$post";
  return (
    <span className="flex min-w-0 items-center gap-3 py-0.5 text-left">
      <SubjectTile subject={subjectOf(x)}/>
      <span className="flex min-w-0 flex-col gap-0.5 leading-snug">
        <Link to={to} params={{ app, case: x.id, comment: x.id, post: x.id } as never} className="line-clamp-2 rounded-sm font-medium outline-ring [overflow-wrap:anywhere] hover:text-brand-ink focus-visible:outline-2">
          <Excerpt of={x} />
        </Link>
        {sub && <span className="text-xs font-normal text-muted-foreground">{sub}</span>}
      </span>
    </span>
  );
}
