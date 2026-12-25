import { EntityIcon } from "@luminyra/console/entity-icon";
import { AppWindow, Eye, FilePenLine, Gavel, History, KeyRound, MessageSquareQuote, MessagesSquare, Trash2, Webhook } from "lucide-react";

const icons = { "post.delete": Trash2, "comment.delete": Trash2, "case.settle": Gavel, "post.read": Eye, "post.read_comments": MessagesSquare, "comment.read": Eye, "case.read": Eye, "case.read_reports": MessageSquareQuote, "user.read_reports": MessageSquareQuote, "app.create": AppWindow, "app.update": AppWindow, "app.ward_key": KeyRound, "app.delete": Trash2, "key.create": KeyRound, "key.revoke": KeyRound, "webhook.save": Webhook, "webhook.delete": Webhook, "filter.save": FilePenLine };
export type Action = keyof typeof icons;
export const actions = Object.keys(icons) as Action[];

// actionKey is where the locales name an action.
export const actionKey = (action: string) => (Object.hasOwn(icons, action) ? (`audit.actions.${action.replace(".", "_") as "post_delete"}` as const) : ("audit.actions.other" as const));

export function ActionTile({ action }: { action: string }) {
  const Icon = Object.hasOwn(icons, action) ? icons[action as Action] : History;
  return <EntityIcon kind="event" mark={<Icon />} className={action.endsWith(".delete") ? "bg-destructive/10 text-destructive" : undefined} />;
}
