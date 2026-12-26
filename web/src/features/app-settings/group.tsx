import { Row } from "@luminyra/console/section";
import { useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useRef, useState } from "react";

import { useSession } from "@/context/session";
import { useDraft } from "@/hooks/use-draft";
import { useKnownApps } from "@/hooks/use-known-apps";
import { api, type AppRules, type AppSettings, pathOf } from "@/lib/api";
import { appSettingsQuery } from "@/lib/queries";
import { rulesFor } from "@/lib/rules";

import { SaveBar, toMistake, useSave } from "./saving";

// useSaveApp saves an app: always all of it, what is shown with what was
// changed.
export function useSaveApp(id: string) {
  const known = useKnownApps();
  const client = useQueryClient();
  return async (change: { enabled?: boolean; rules?: Partial<AppRules> }, revision?: string) => {
    const s = client.getQueryData(appSettingsQuery(id).queryKey)!;
    const next = await api.put<AppSettings>(pathOf(id, []), { revision: revision ?? s.revision, enabled: change.enabled ?? s.app.enabled, rules: rulesFor(s.rules, change.rules ?? {}, s.app.stopped) });
    client.setQueryData(appSettingsQuery(id).queryKey, next);
    known.put(next.app);
    return next;
  };
}

// useMayEdit says whether the rules of an app can be changed now: by whoever
// has the role for it, once murmur can read them.
export const useMayEdit = (s: AppSettings) => useSession().me.settings && !s.app.problem;

// Group is a few rules that belong together and are saved together. read takes
// them out of the rules, and write puts them back.
export function Group<T>({ of: s, title, description, read, write, wrong, ask, children }: { of: AppSettings; title: string; description?: ReactNode; read: (rules: AppRules) => T; write: (value: T, rules: AppRules) => Partial<AppRules>; wrong?: (value: T) => boolean; ask?: (value: T) => string[]; children: (field: { value: T; set: (value: T) => void; tried: boolean; readOnly: boolean }) => ReactNode }) {
  const form = useRef<HTMLFormElement>(null);
  const [tried, setTried] = useState(false);
  const may = useMayEdit(s);
  const send = useSaveApp(s.app.appId);
  const savedOf = (x: AppSettings) => ({ value: read(x.rules), revision: x.revision });
  const draft = useDraft(savedOf(s));
  const save = useSave({ draft, savedOf, ask, read: appSettingsQuery(s.app.appId), send: (value: T, revision) => send({ rules: write(value, s.rules) }, revision) });
  return (
    <Row title={title} description={description}>
      <form
        ref={form}
        noValidate
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          setTried(true);
          if (wrong?.(draft.value)) toMistake(form);
          else if (draft.dirty) save.submit();
        }}
      >
        {children({ value: draft.value, set: draft.set, tried, readOnly: !may })}
        {may && <SaveBar save={{ ...save, discard: () => { save.discard(); setTried(false); } }} dirty={draft.dirty} />}
      </form>
    </Row>
  );
}
