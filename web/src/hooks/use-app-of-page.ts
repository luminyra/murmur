import { useHost, useHostApp } from "@luminyra/console/embed";
import { useLocation, useNavigate, useParams, useSearch } from "@tanstack/react-router";

import { listOf } from "@/components/layout/nav";
import { useSession } from "@/context/session";

// useAppOfPage ties the app of the open page to the one picked in the page this
// console is embedded in. Every page is of one app, but the audit log, which
// is of one or of all, and the first, which leads to an app's. The page is
// shown once the two agree, and when murmur serves that app.
export function useAppOfPage(): { agreed: boolean; served: boolean } {
  const { me } = useSession();
  const pathname = useLocation({ select: (l) => l.pathname });
  const { app: of } = useParams({ strict: false });
  const { app: only } = useSearch({ strict: false });
  const navigate = useNavigate();
  const audit = pathname === "/audit";
  const page = of ?? (audit ? (only ?? "") : pathname === "/" ? "" : null);
  const agreed = useHostApp(
    page,
    (next) => {
      if (audit) void navigate({ to: "/audit", search: (was: object) => ({ ...was, app: next || undefined }), replace: true });
      // A post, a case or a user's record is one app's: another has its own.
      else void navigate({ to: `/apps/${encodeURIComponent(next)}${listOf(pathname)}` as "/", replace: true });
    },
    !audit,
  );
  return { agreed, served: !of || me.apps.some((a) => a.appId === of) };
}

// useAuditSearch is what a link to the audit log takes along of the app picked
// in the host.
export function useAuditSearch(): { app: string } | undefined {
  const app = useHost()?.app;
  return app ? { app } : undefined;
}
