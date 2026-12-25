// The IDs that murmur makes begin with what they are of.
const kinds = { pst_: "post", cmt_: "comment", cas_: "case" } as const;

export type Kind = (typeof kinds)[keyof typeof kinds] | "user";

// kindOfId is what a text may be the ID of, or undefined for one that is none:
// a word in letters alone is somebody looking for a page. murmur takes IDs of
// 128 bytes at most.
export function kindOfId(text: string): Kind | undefined {
  if (!/^[\x21-\x7e]{6,128}$/.test(text)) return undefined;
  const made = kinds[text.slice(0, 4) as keyof typeof kinds];
  return made ?? (/\d/.test(text) ? "user" : undefined);
}
