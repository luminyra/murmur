import { useTranslation } from "react-i18next";

import type { Actor, Withheld } from "@/lib/api";

// useWords says what murmur, or an app, knows by a code in plain words. An app
// names its reactions and its kinds of report itself: one that the console does
// not know is shown as the app writes it.
export function useWords() {
  const { t, i18n } = useTranslation();
  const own = (group: string, word: string) => (i18n.exists(`${group}.${word}`) ? t(`${group}.${word}` as "kinds.spam") : word.replaceAll("_", " "));
  return {
    kind: (kind: string) => own("kinds", kind),
    reaction: (name: string) => own("reactions", name),
    // setting names a setting of an app, as the audit log has it.
    setting: (name: string) => own("settings", name.replace("limits.", "limit_")),
    ref: (kind: string) => own("refs", kind),
    actor: (actor: Actor) => t(`actors.${actor}`),
    withheld: (why: Withheld) => t(`withheld.${why as "WITHHELD_DELETED"}`),
    // type names the kind of a file by its media type.
    type: (contentType: string) => {
      const family = contentType === "application/pdf" ? "pdf" : contentType.split("/")[0];
      return i18n.exists(`files.${family}`) ? t(`files.${family}` as "files.image") : t("files.other");
    },
  };
}
