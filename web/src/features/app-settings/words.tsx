import { ErrorAlert } from "@luminyra/console/error-alert";
import { PageHeader } from "@luminyra/console/page-header";
import { Section } from "@luminyra/console/section";
import { Segmented } from "@luminyra/console/segmented";
import { Button } from "@luminyra/console/ui/button";
import { Field, FieldDescription, FieldError, FieldLabel } from "@luminyra/console/ui/field";
import { Input } from "@luminyra/console/ui/input";
import { Skeleton } from "@luminyra/console/ui/skeleton";
import { useQuery } from "@tanstack/react-query";
import { getRouteApi } from "@tanstack/react-router";
import { cn } from "cn";
import { ArrowDownToLine, Search } from "lucide-react";
import { type RefObject, useDeferredValue, useId, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { Unsaved } from "@/components/unsaved";
import { useSession } from "@/context/session";
import { useDraft } from "@/hooks/use-draft";
import { api, ApiError, pathOf, type WordList } from "@/lib/api";
import { count, size } from "@/lib/format";
import { wordListQuery } from "@/lib/queries";
import { find, lineAt, lineOf, maxBytes, placeOf, tally, typedLines } from "@/lib/words";

import { NeedsRole } from "./needs-role";
import { SaveBar, Unusable, useSave } from "./saving";

const page = getRouteApi("/apps/$app/settings/words");

// WordListPage is the words that what users write is checked against.
export function WordListPage() {
  const { t } = useTranslation();
  const { app } = page.useParams();
  const q = useQuery(wordListQuery(app));
  return (
    <Unsaved>
      <PageHeader title={t("wordList.title")} description={t("wordList.description")} />
      <div className="flex flex-col gap-5">
        <NeedsRole />
        <ErrorAlert error={q.data ? null : q.error} />
        {q.isPending && <Skeleton className="h-96 rounded-xl" role="status" aria-label={t("common.loading")} />}
        {q.data && <Shown key={app} app={app} list={q.data} />}
      </div>
    </Unsaved>
  );
}

const modes = ["WORD_LIST_MODE_OFF", "WORD_LIST_MODE_MASK", "WORD_LIST_MODE_REJECT"] as const;
type Value = Pick<WordList, "mode" | "words">;

// Compared as they are: a text of 1 MB is not written as JSON at each key.
const same = (a: Value, b: Value) => a.mode === b.mode && a.words === b.words;

function Shown({ app, list }: { app: string; list: WordList }) {
  const { t } = useTranslation();
  const { me } = useSession();
  const id = useId();
  const area = useRef<HTMLTextAreaElement>(null);
  const savedOf = (l: WordList) => ({ value: { mode: l.mode, words: typedLines(l.words) }, revision: l.revision });
  const saved = useMemo(() => savedOf(list), [list]);
  const draft = useDraft<Value>(saved, same);
  const { value, set } = draft;
  const text = useDeferredValue(value.words);
  const now = useMemo(() => tally(text), [text]);
  const [tried, setTried] = useState(false);
  const save = useSave({
    draft,
    savedOf,
    read: wordListQuery(app),
    ask: (v: Value) => (tally(v.words).words === 0 && tally(saved.value.words).words > 0 ? [t("wordList.emptied")] : []),
    send: (v: Value, revision) => api.put<WordList>(pathOf(app, ["wordList"]), { revision, ...v }),
  });
  const refused = save.error instanceof ApiError && save.error.field === "words" ? save.error : undefined;
  // murmur says which line is wrong, or which word.
  const line = useMemo(() => (refused ? refused.line || (refused.word ? lineOf(value.words, refused.word) : 0) : 0), [refused]);
  const mistake = (v: Value) => {
    const { words, bytes } = tally(v.words);
    return bytes > maxBytes ? t("invalid.wordsSize") : v.mode !== "WORD_LIST_MODE_OFF" && !words ? t("invalid.wordsNone") : "";
  };
  const tooBig = now.bytes > maxBytes;
  const problem = tooBig ? t("invalid.wordsSize") : tried && !now.words ? mistake({ ...value, words: text }) : (refused?.message ?? "");
  return (
    <>
      {list.problem && <Unusable title={t("wordList.problem")} problem={list.problem}>{t("wordList.problemHint")}</Unusable>}
      <Section title={t("wordList.settings")}>
        <form
          noValidate
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault();
            setTried(true);
            if (mistake(value)) area.current?.focus();
            else save.submit();
          }}
        >
          <Field>
            <span className="text-sm font-medium">{t("wordList.mode")}</span>
            {me.settings && <Segmented label={t("wordList.mode")} className="w-fit!" value={value.mode} onChange={(mode) => set({ ...value, mode })} items={modes.map((m) => ({ value: m, label: t(`wordList.modes.${m}`) }))} />}
            <FieldDescription>{t(`wordList.hints.${value.mode}`)}</FieldDescription>
          </Field>
          <Field data-invalid={!!problem}>
            <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
              <FieldLabel htmlFor={id}>{t("wordList.words")}</FieldLabel>
              <Finder area={area} />
            </div>
            {/* The field keeps its text itself, as React would copy all of it at
                each key. No line wraps, so that each has the same height. */}
            <textarea
              key={draft.epoch}
              ref={area}
              id={id}
              defaultValue={value.words}
              readOnly={!me.settings}
              wrap="off"
              spellCheck={false}
              autoComplete="off"
              autoCapitalize="none"
              aria-invalid={!!problem}
              aria-describedby={`${problem ? `${id}-error ` : ""}${id}-size ${id}-hint`}
              onChange={(e) => set({ ...value, words: e.target.value })}
              className="control block h-[max(16rem,55svh)] w-full resize-y overflow-auto px-3.5 py-2 font-mono leading-6 md:pointer-fine:text-[13px]"
            />
            <p id={`${id}-size`} className={cn("text-sm tabular-nums", tooBig ? "text-destructive" : "text-muted-foreground")}>
              {[t("wordList.count", { count: now.words, n: count(now.words) }), now.allowed > 0 && t("wordList.allowed", { count: now.allowed, n: count(now.allowed) }), t("wordList.size", { size: size(now.bytes), max: size(maxBytes) })].filter(Boolean).join(" · ")}
            </p>
            {problem && (
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <FieldError id={`${id}-error`}>{refused && line && !refused.line ? t("wordList.onLine", { line: count(line), problem }) : problem}</FieldError>
                {!!line && <Button type="button" size="sm" variant="outline" onClick={() => show(area, ...placeOf(area.current?.value ?? "", line), true)}><ArrowDownToLine />{t("wordList.toLine", { line: count(line) })}</Button>}
              </div>
            )}
            <FieldDescription id={`${id}-hint`} className="whitespace-pre-line">{t("wordList.format")}</FieldDescription>
          </Field>
          {me.settings && <SaveBar save={{ ...save, discard: () => { save.discard(); setTried(false); } }} dirty={draft.dirty} always={!!list.problem} error={refused ? null : save.error} />}
        </form>
      </Section>
    </>
  );
}

// show selects a part of the text and scrolls to it.
function show(area: RefObject<HTMLTextAreaElement | null>, start: number, end: number, focus = false) {
  const field = area.current;
  if (!field) return;
  field.setSelectionRange(start, end);
  const height = parseFloat(getComputedStyle(field).lineHeight);
  field.scrollTop = Math.max(0, (lineAt(field.value, start) - 1) * height - field.clientHeight / 3);
  field.scrollLeft = 0;
  if (focus) field.focus({ preventScroll: true });
}

// Finder looks for a word in the list. Enter goes on to the next.
function Finder({ area }: { area: RefObject<HTMLTextAreaElement | null> }) {
  const { t } = useTranslation();
  const [sought, setSought] = useState("");
  const [at, setAt] = useState<number>();
  const next = () => {
    const field = area.current;
    if (!field || !sought.trim()) return;
    const start = find(field.value, sought.trim(), at ? field.selectionEnd : 0);
    setAt(start < 0 ? 0 : lineAt(field.value, start));
    if (start >= 0) show(area, start, start + sought.trim().length);
  };
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 max-sm:w-full">
      <span role="status" className="text-sm text-muted-foreground tabular-nums">{at === undefined ? "" : at ? t("wordList.found", { line: count(at) }) : t("wordList.notFound")}</span>
      <span className="relative max-sm:w-full">
        <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
        <Input type="search" enterKeyHint="search" value={sought} aria-label={t("wordList.find")} placeholder={t("wordList.find")} spellCheck={false} autoComplete="off" className="h-9 pl-9 sm:w-60" onChange={(e) => { setSought(e.target.value); setAt(undefined); }} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); next(); } }} />
      </span>
    </div>
  );
}
