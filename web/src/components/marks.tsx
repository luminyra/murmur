import { StatusPill } from "@luminyra/console/cells";
import { EntityIcon } from "@luminyra/console/entity-icon";
import { color } from "@luminyra/console/lib/chart-colors";
import { cn } from "cn";
import { Globe, Lock, MessageSquare, Newspaper, Users } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useWords } from "@/hooks/use-words";
import type { Case, Resolution, State, Subject, Visibility } from "@/lib/api";
import { count, int } from "@/lib/format";

// A post and a comment have one icon and one color each, also in the charts.
const subjects = { SUBJECT_POST: { icon: Newspaper, slot: 0 }, SUBJECT_COMMENT: { icon: MessageSquare, slot: 1 } };
export const subjectIcon = (s: Subject) => subjects[s].icon;
export const subjectColor = (s: Subject) => color(subjects[s].slot);

export function SubjectTile({ subject, className }: { subject: Subject; className?: string }) {
  const Icon = subjectIcon(subject);
  return <EntityIcon kind="event" mark={<Icon />} color={subjectColor(subject)} className={cn("size-8 rounded-lg", className)} />;
}

const sights: Record<Visibility, { icon: typeof Globe; key: "everyone" | "audiences" | "author" }> = {
  VISIBILITY_EVERYONE: { icon: Globe, key: "everyone" },
  VISIBILITY_AUDIENCES: { icon: Users, key: "audiences" },
  VISIBILITY_AUTHOR: { icon: Lock, key: "author" },
};

// Audience is who sees something: everyone, a few audiences by the names that
// the app gave them, or its author alone.
export function Audience({ of: { visibility, audiences }, whole }: { of: { visibility: Visibility; audiences: string[] }; whole?: boolean }) {
  const { t } = useTranslation();
  const { icon: Icon, key } = sights[visibility];
  const names = audiences.join(", ");
  return (
    <span className={cn("inline-flex max-w-full min-w-0 items-start gap-1.5", !whole && "sm:max-w-44")} title={names || undefined}>
      <Icon className="mt-0.75 size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="flex min-w-0 flex-col text-left leading-snug">
        <span>{t(`visibility.${key}`)}</span>
        {names && <span className={cn("font-mono text-xs text-muted-foreground", whole ? "[overflow-wrap:anywhere]" : "truncate")}>{names}</span>}
      </span>
    </span>
  );
}

// StatePill is whether a post or a comment is there.
export function StatePill({ state }: { state: State }) {
  const { t } = useTranslation();
  return <StatusPill tone={state === "STATE_LIVE" ? "ok" : state === "STATE_TAKEN_DOWN" ? "bad" : "off"}>{t(`states.${state}`)}</StatusPill>;
}

// ResolutionPill is what became of a case.
export function ResolutionPill({ resolution }: { resolution: Resolution }) {
  const { t } = useTranslation();
  return <StatusPill tone={resolution === "RESOLUTION_UNSPECIFIED" ? "warn" : resolution === "RESOLUTION_TAKEN_DOWN" ? "bad" : "off"}>{t(`resolutions.${resolution}`)}</StatusPill>;
}

// Kinds is what something was reported for, the most frequent first, and how
// often where that says more than the number of reports.
export function Kinds({ kinds, className }: { kinds: Case["kinds"]; className?: string }) {
  const words = useWords();
  return (
    <span className={cn("inline-flex flex-wrap gap-1.5", className)}>
      {kinds.map((k) => (
        <span key={k.kind} className="inline-flex h-6 items-center gap-1.5 rounded-md bg-muted px-2 text-xs font-medium whitespace-nowrap">
          {words.kind(k.kind)}
          {kinds.length > 1 && <span className="text-muted-foreground tabular-nums">{count(int(k.count))}</span>}
        </span>
      ))}
    </span>
  );
}
