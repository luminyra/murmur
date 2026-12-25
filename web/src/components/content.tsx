import { EntityIcon } from "@luminyra/console/entity-icon";
import { ErrorAlert } from "@luminyra/console/error-alert";
import { Facts } from "@luminyra/console/facts";
import { Badge } from "@luminyra/console/ui/badge";
import { Button } from "@luminyra/console/ui/button";
import { Spinner } from "@luminyra/console/ui/spinner";
import { Eye, File, FileText, Film, Image, Link2, MapPin, Music, ScrollText } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Unsaid } from "@/components/excerpt";
import type { Opened } from "@/hooks/use-opened";
import { useWords } from "@/hooks/use-words";
import type { PostContent, Withheld } from "@/lib/api";

const files: Record<string, typeof File> = { image: Image, video: Film, audio: Music, text: FileText, application: FileText };

// Content is what a post says, or a comment, which has a text alone. A file is
// known by its key and type: murmur never has the file itself.
export function Content({ content: c, withheld }: { content: PostContent; withheld: Withheld }) {
  const { t } = useTranslation();
  const words = useWords();
  const attributes = Object.entries(c.attributes);
  return (
    <>
      {withheld !== "WITHHELD_UNSPECIFIED" ? <p className="text-sm"><Unsaid why={withheld} /></p> : c.text ? <p className="max-w-3xl text-[0.9375rem] leading-7 [overflow-wrap:anywhere] whitespace-pre-wrap">{c.text}</p> : <p className="text-sm text-muted-foreground">{t("posts.noText")}</p>}
      {(c.tags.length > 0 || c.place) && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
          {c.tags.length > 0 && <span className="flex flex-wrap gap-1.5">{c.tags.map((x) => <Badge key={x} variant="secondary">#{x}</Badge>)}</span>}
          {c.place && <span className="inline-flex items-center gap-1.5 text-muted-foreground"><MapPin className="size-3.5" aria-hidden="true" />{c.place}</span>}
        </div>
      )}
      {c.refs.length > 0 && (
        <ul aria-label={t("posts.refs")} className="flex flex-col gap-2">
          {c.refs.map((r) => (
            <li key={`${r.kind} ${r.id}`} className="flex items-center gap-2.5 text-sm">
              <EntityIcon kind="event" mark={<Link2 />} />
              <span className="min-w-0 leading-snug">
                <span className="[overflow-wrap:anywhere]">{r.title || words.ref(r.kind)}</span>
                <span className="block font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">{r.kind} · {r.id}</span>
              </span>
            </li>
          ))}
        </ul>
      )}
      {c.attachments.length > 0 && (
        <div className="flex flex-col gap-2">
          <ul aria-label={t("posts.files")} className="grid gap-2 sm:grid-cols-2">
            {c.attachments.map((a, i) => {
              const Icon = files[a.contentType.split("/")[0]] ?? File;
              return (
                <li key={i} className="flex min-w-0 items-center gap-2.5 rounded-lg border px-3 py-2 text-sm">
                  <EntityIcon kind="template" mark={<Icon />} />
                  <span className="min-w-0 leading-snug">
                    {words.type(a.contentType)} <span className="text-xs text-muted-foreground">{a.contentType}</span>
                    {a.key && <span className="block font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">{a.key}</span>}
                  </span>
                </li>
              );
            })}
          </ul>
          <p className="text-xs text-pretty text-muted-foreground">{t("posts.filesHint")}</p>
        </div>
      )}
      {attributes.length > 0 && (
        <div className="border-t pt-4">
          <p className="mb-3 text-xs text-muted-foreground">{t("posts.attributes")}</p>
          <Facts items={attributes.map(([k, v]) => [<span key={k} className="[overflow-wrap:anywhere]">{k}</span>, v])} />
        </div>
      )}
    </>
  );
}

// OpenFirst stands where the text of something would that is not for everyone:
// it says that opening it is recorded, and opens it.
export function OpenFirst({ of: { open, opening, error }, children, label }: { of: Pick<Opened<unknown>, "open" | "opening" | "error">; children: ReactNode; label: string }) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-start gap-3 text-sm">
        <EntityIcon kind="event" mark={<ScrollText />} className="size-9 rounded-lg bg-brand-wash text-brand-ink" />
        <div className="flex max-w-2xl min-w-0 flex-col gap-1 text-pretty">
          <p>{children}</p>
          <p className="text-muted-foreground">{t("opening.recorded")}</p>
        </div>
      </div>
      <Button className="w-fit sm:ml-12" disabled={opening} onClick={open}>
        {opening ? <Spinner /> : <Eye />}
        {label}
      </Button>
      <ErrorAlert error={error} />
    </div>
  );
}
