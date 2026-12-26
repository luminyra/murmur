import { z } from "zod";

import { i18n } from "./text.ts";

// note is why an operator does something, if they say, and reason where they
// must. The messages follow the console's language.
export const note = z.string().trim().max(500, { error: () => i18n.t("forms.tooLong", { max: 500 }) });
export const reason = note.min(1, { error: () => i18n.t("forms.reason") });

export const required = z.string().trim().min(1, { error: () => i18n.t("forms.required") });
export const keyName = required.max(64, { error: () => i18n.t("forms.tooLong", { max: 64 }) });
