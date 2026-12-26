import { useQueryClient } from "@tanstack/react-query";

import type { App, Me } from "@/lib/api";

// useKnownApps tells the rest of the console of an app that was added, changed
// or deleted: the apps are read once, with who signed in.
export function useKnownApps() {
  const client = useQueryClient();
  const change = (to: (apps: App[]) => App[]) => client.setQueriesData<Me>({ queryKey: ["me"] }, (me) => me && { ...me, apps: to(me.apps) });
  const others = (apps: App[], id: string) => apps.filter((a) => a.appId !== id);
  return {
    put: (app: App) => change((apps) => [...others(apps, app.appId), app].sort((a, b) => (a.appId < b.appId ? -1 : 1))),
    drop: (id: string) => change((apps) => others(apps, id)),
  };
}
