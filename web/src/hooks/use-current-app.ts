import { useHost } from "@luminyra/console/embed";
import { useParams } from "@tanstack/react-router";

import { unknown, useApps } from "@/hooks/use-apps";
import type { App } from "@/lib/api";

const storageKey = "murmur.app";

// useCurrentApp is the app whose pages the sidebar lists: the one whose page is
// open, else the one opened last in this browser, else the first. In a unified
// console it is the one picked there, and none while that is at every app: a
// guess would seem to be its pick.
export function useCurrentApp(): App | undefined {
  const apps = useApps();
  const host = useHost();
  const { app: open } = useParams({ strict: false });
  const of = (id: string | null | undefined) => apps.find((a) => a.appId === id);
  const current = of(open);
  if (current) localStorage.setItem(storageKey, current.appId);
  if (current) return current;
  if (host) return host.app ? (of(host.app) ?? unknown(host.app)) : apps.length === 1 ? apps[0] : undefined;
  return of(localStorage.getItem(storageKey)) ?? apps[0];
}
