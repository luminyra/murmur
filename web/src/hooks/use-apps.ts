import { useAppProfiles } from "@luminyra/console/lib/apps";
import { useMemo } from "react";

import { useSession } from "@/context/session";
import type { App } from "@/lib/api";

// useApps is murmur's apps under the names, and with the icons, that they have
// at ward. murmur sends both as it knows them, or the ID for a name; what ward
// tells the browser is newer.
export function useApps(): App[] {
  const { config, me } = useSession();
  const ids = useMemo(() => me.apps.map((a) => a.appId), [me.apps]);
  const profiles = useAppProfiles(config.issuer, ids);
  return useMemo(
    () =>
      me.apps.map((a) => {
        const known = profiles.get(a.appId);
        return known ? { ...a, name: known.name || a.name, iconUrl: known.icon_url } : a;
      }),
    [me.apps, profiles],
  );
}

// unknown is an app that is none of murmur's.
export const unknown = (id: string): App => ({ appId: id, name: id, iconUrl: "", reportsEnabled: false, reportKinds: [], enabled: true, problem: "", stopped: false });

// useApp is one of the apps, by its ID.
export function useApp(id: string): App {
  return useApps().find((a) => a.appId === id) ?? unknown(id);
}

// markOf is how AppMark draws an app.
export const markOf = (a: App) => ({ id: a.appId, name: a.name, icon: a.iconUrl });
