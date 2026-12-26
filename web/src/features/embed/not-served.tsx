import { Unserved } from "@luminyra/console/embed";
import { useParams } from "@tanstack/react-router";
import { lazy, Suspense } from "react";

const AddAppButton = lazy(() => import("@/features/app-settings/add-app").then((m) => ({ default: m.AddAppButton })));

// NotServed is a page of an app that is none of murmur's, which whoever has the
// role for it can change on the spot.
export function NotServed() {
  const { app } = useParams({ strict: false });
  return (
    <>
      <Unserved />
      <Suspense>
        <AddAppButton appId={app} className="mx-auto mt-5 flex" />
      </Suspense>
    </>
  );
}
