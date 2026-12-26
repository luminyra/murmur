import { ConfirmDialog } from "@luminyra/console/confirm-dialog";
import { useBlocker } from "@tanstack/react-router";
import { createContext, type ReactNode, useContext, useEffect, useId, useRef } from "react";
import { useTranslation } from "react-i18next";

const UnsavedContext = createContext<Set<string>>(new Set());

// Unsaved asks before a page is left on which something was typed and not
// saved. Its forms say so by useUnsaved.
export function Unsaved({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const typed = useRef(new Set<string>());
  const leaving = useBlocker({ shouldBlockFn: ({ current, next }) => typed.current.size > 0 && current.pathname !== next.pathname, enableBeforeUnload: () => typed.current.size > 0, withResolver: true });
  return (
    <UnsavedContext value={typed.current}>
      {children}
      <ConfirmDialog
        open={leaving.status === "blocked"}
        onOpenChange={(open) => !open && leaving.reset?.()}
        title={t("unsaved.title")}
        description={t("unsaved.description")}
        confirmLabel={t("unsaved.leave")}
        done={null}
        onConfirm={async () => leaving.proceed?.()}
      />
    </UnsavedContext>
  );
}

// useUnsaved tells the page whether a form has something that is not saved. It
// returns what forgets all of them, for a page that is left for good.
export function useUnsaved(dirty: boolean): () => void {
  const typed = useContext(UnsavedContext);
  const id = useId();
  useEffect(() => {
    if (dirty) typed.add(id);
    return () => void typed.delete(id);
  }, [typed, id, dirty]);
  return () => typed.clear();
}
