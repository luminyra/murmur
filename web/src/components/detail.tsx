import { DetailError, DetailHeaderSkeleton } from "@luminyra/console/detail-header";
import { PageHeader } from "@luminyra/console/page-header";
import { Section } from "@luminyra/console/section";
import { useTranslation } from "react-i18next";

import { OpenFirst } from "@/components/content";
import type { Opened } from "@/hooks/use-opened";

// detailColumns sets a page of one thing: what it is, and beside it what is
// known around it.
export const detailColumns = "grid grid-cols-1 items-start gap-5 xl:grid-cols-[minmax(0,1fr)_22rem] [&>*]:flex [&>*]:min-w-0 [&>*]:flex-col [&>*]:gap-5";

// Unopened is the page of a thing of which nothing is known yet: placeholders
// while it is read, why it could not be, or, where no list told for whom it is,
// that opening it may be recorded.
export function Unopened({ of: opened, id, name }: { of: Opened<unknown>; id: string; name: string }) {
  const { t } = useTranslation();
  if (!opened.shut) return opened.error ? <DetailError name={name} error={opened.error} /> : <DetailHeaderSkeleton name={name} />;
  return (
    <>
      <PageHeader title={name} description={<span className="font-mono text-[13px] break-all">{id}</span>} />
      <Section title={t("opening.title")}>
        <OpenFirst of={opened} label={t("opening.openAnyway")}>
          {t(opened.told ? "opening.told" : "opening.unknown")}
        </OpenFirst>
      </Section>
    </>
  );
}
