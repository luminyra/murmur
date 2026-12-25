import { Flag, LayoutDashboard, type LucideIcon, MessagesSquare, Newspaper, ScrollText } from "lucide-react";

export interface NavItem {
  path: string;
  label: "overview" | "reports" | "posts" | "comments" | "audit";
  icon: LucideIcon;
}

export interface NavGroup {
  title: "app" | "records";
  items: NavItem[];
}

// nav lists the console's pages: those of the current app, if there is one,
// and the audit log. Both roles see them all, and what a viewer cannot do is
// left off the pages themselves. A user has a page too, which no list leads
// to: murmur has none of its users.
export function nav(app?: string): NavGroup[] {
  const at = `/apps/${encodeURIComponent(app ?? "")}`;
  return [
    ...(app
      ? [
          {
            title: "app" as const,
            items: [
              { path: at, label: "overview" as const, icon: LayoutDashboard },
              { path: `${at}/reports`, label: "reports" as const, icon: Flag },
              { path: `${at}/posts`, label: "posts" as const, icon: Newspaper },
              { path: `${at}/comments`, label: "comments" as const, icon: MessagesSquare },
            ],
          },
        ]
      : []),
    { title: "records", items: [{ path: "/audit", label: "audit", icon: ScrollText }] },
  ];
}

// listOf is the list that an app's page is of, as the end of an address: empty
// for its overview and for a user.
export const listOf = (pathname: string) => /^\/apps\/[^/]+(\/(?:reports|posts|comments))/.exec(pathname)?.[1] ?? "";

// within says whether the open page is an item's own or one below it. The
// overview has all pages of its app below it.
export function within(pathname: string, item: NavItem): boolean {
  return pathname === item.path || (item.label !== "overview" && pathname.startsWith(`${item.path}/`));
}
