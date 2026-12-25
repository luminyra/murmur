import { Badge } from "@luminyra/console/ui/badge";
import { When } from "@luminyra/console/when";
import { useTranslation } from "react-i18next";

import { useWords } from "@/hooks/use-words";
import type { Comment, Post } from "@/lib/api";
import { int } from "@/lib/format";

// useSub writes the line under a post or a comment in a list: how it was
// deleted, or that it waits for somebody, or what files it has.
export function useSub() {
  const { t } = useTranslation();
  const words = useWords();
  return (x: Post | Comment) => {
    if (x.deletion) {
      return (
        <>
          {words.actor(x.deletion.actor)} · <When value={x.deletion.time} />
          {x.deletion.reason && <span className="block [overflow-wrap:anywhere]">{t("cases.because", { reason: x.deletion.reason })}</span>}
        </>
      );
    }
    const files = "content" in x && x.withheld === "WITHHELD_UNSPECIFIED" && x.content.text ? x.content.attachments.length : 0;
    if (!int(x.openReportCount) && !files && !x.byBackend) return null;
    return (
      <span className="mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-1">
        {int(x.openReportCount) > 0 && <Badge variant="warning">{t("cases.reportedBy", { count: int(x.openReportCount) })}</Badge>}
        {files > 0 && <span>{t("posts.fileCount", { count: files })}</span>}
        {x.byBackend && <span>{t("posts.byBackend")}</span>}
      </span>
    );
  };
}
