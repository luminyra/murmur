import { AppMark } from "@luminyra/console/app-mark";
import { CommandPalette, PaletteGroup, PaletteRow } from "@luminyra/console/command-palette";
import { useHost } from "@luminyra/console/embed";
import type { CommandMenuProps } from "@luminyra/console/shell";
import { useNavigate } from "@tanstack/react-router";
import { Flag, MessageSquare, Newspaper, User } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { nav } from "@/components/layout/nav";
import { useSession } from "@/context/session";
import { useAuditSearch } from "@/hooks/use-app-of-page";
import { markOf, useApps } from "@/hooks/use-apps";
import { useCurrentApp } from "@/hooks/use-current-app";
import { kindOfId } from "@/lib/id";

// CommandMenu jumps to a page or an app, opens a post, a comment, a case or a
// user by its ID, and changes the console's preferences, from the keyboard. It
// finds no texts: murmur cannot search them.
export default function CommandMenu({ open, onOpenChange }: CommandMenuProps) {
  const { t } = useTranslation();
  const { signOut } = useSession();
  const navigate = useNavigate();
  const hosted = !!useHost();
  const current = useCurrentApp();
  const apps = useApps();
  const search = useAuditSearch();
  const [query, setQuery] = useState("");
  const typed = query.trim();
  const kind = kindOfId(typed);
  const app = current?.appId ?? "";
  const rows = {
    post: { icon: Newspaper, title: t("finder.post"), runs: () => navigate({ to: "/apps/$app/posts/$post", params: { app, post: typed } }) },
    comment: { icon: MessageSquare, title: t("finder.comment"), runs: () => navigate({ to: "/apps/$app/comments/$comment", params: { app, comment: typed } }) },
    case: { icon: Flag, title: t("finder.case"), runs: () => navigate({ to: "/apps/$app/reports/$case", params: { app, case: typed } }) },
    user: { icon: User, title: t("finder.user"), runs: () => navigate({ to: "/apps/$app/users/$user", params: { app, user: typed } }) },
  };
  return (
    <CommandPalette open={open} onOpenChange={onOpenChange} query={query} onQueryChange={setQuery} onSignOut={signOut}>
      <PaletteGroup heading={t("finder.pages")}>
        {nav(current?.appId).flatMap((g) =>
          g.items.map((item) => (
            <PaletteRow key={item.path} value={`page ${item.path}`} keywords={[t(`nav.pages.${item.label}`), item.label]} icon={item.icon} title={t(`nav.pages.${item.label}`)} sub={g.title === "app" ? current?.name : undefined} opens={{ path: item.path, search: item.label === "audit" ? search : undefined }} />
          )),
        )}
      </PaletteGroup>

      {kind && current && (
        <PaletteGroup heading={t("finder.lookUp", { name: current.name })}>
          <PaletteRow key={`${kind} ${typed}`} value={`look up ${kind} ${typed}`} keywords={[typed]} sub={typed} {...rows[kind]} />
        </PaletteGroup>
      )}

      {!hosted && apps.length > 1 && (
        <PaletteGroup heading={t("nav.apps")}>
          {apps.map((a) => (
            <PaletteRow key={a.appId} value={`app ${a.appId}`} keywords={[a.name, a.appId]} mark={<AppMark {...markOf(a)} size="sm" beside />} title={a.name} sub={a.appId} opens={{ title: a.name, path: `/apps/${encodeURIComponent(a.appId)}` }} />
          ))}
        </PaletteGroup>
      )}
    </CommandPalette>
  );
}
