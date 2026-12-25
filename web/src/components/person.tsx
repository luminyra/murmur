import { tintOf } from "@luminyra/console/lib/avatar";
import { Link } from "@tanstack/react-router";
import { cn } from "cn";
import { User, UserX } from "lucide-react";
import { useTranslation } from "react-i18next";

import { short } from "@/lib/format";

// PersonMark stands for a user. murmur knows no names: a color of their own
// tells people apart in a list.
export function PersonMark({ id, className }: { id: string; className?: string }) {
  const Icon = id ? User : UserX;
  return (
    <span aria-hidden="true" className={cn("grid size-7 shrink-0 place-items-center rounded-full [&_svg]:size-3.5", id ? tintOf(id) : "bg-muted text-muted-foreground", className)}>
      <Icon />
    </span>
  );
}

// Person is a user in a list or a text, by their ID at ward, leading to what
// they did. Of a user whom ward deleted there is none left.
export function Person({ app, id, bare, whole }: { app: string; id: string; bare?: boolean; whole?: boolean }) {
  const { t } = useTranslation();
  const mark = !bare && <PersonMark id={id} className="size-5 [&_svg]:size-3" />;
  if (!id) {
    return (
      <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-muted-foreground">
        {mark}
        {t("users.gone")}
      </span>
    );
  }
  return (
    <Link to="/apps/$app/users/$user" params={{ app, user: id }} title={id} className={cn("inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-sm align-bottom outline-ring hover:text-brand-ink focus-visible:outline-2", bare && "text-link hover:underline")}>
      {mark}
      <span className={cn("min-w-0 font-mono text-[13px]", whole ? "[overflow-wrap:anywhere]" : "truncate")}>{whole ? id : short(id)}</span>
    </Link>
  );
}
