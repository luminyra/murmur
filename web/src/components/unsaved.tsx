import { Unsaved as Asks } from "@luminyra/console/unsaved";
import { createContext, type ReactNode, useContext, useEffect, useId, useRef } from "react";

const UnsavedContext = createContext<Set<string>>(new Set());

// Unsaved asks before a page is left on which something was typed and not
// saved. Its forms say so by useUnsaved.
export function Unsaved({ children }: { children: ReactNode }) {
  const typed = useRef(new Set<string>());
  return (
    <UnsavedContext value={typed.current}>
      {children}
      <Asks dirty={() => typed.current.size > 0} />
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
