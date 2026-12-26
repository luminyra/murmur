// A word list is a text of up to 1 MB in the format of
// https://github.com/luminyra/comb, a word to a line. murmur says what is wrong
// with it when it is saved; the console counts, and finds lines.

export const maxBytes = 1 << 20;

export interface Tally {
  words: number;
  // allowed are the words under [allow], which are let through.
  allowed: number;
  bytes: number;
}

export function tally(text: string): Tally {
  const out = { words: 0, allowed: 0, bytes: new TextEncoder().encode(text).length };
  let allow = false;
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (!line || line[0] === "#") continue;
    if (line[0] === "[") allow = line.slice(1, -1).trim() === "allow";
    else if (allow) out.allowed++;
    else out.words++;
  }
  return out;
}

// typedLines is a text as a text field has it, which knows one end of a line.
export const typedLines = (text: string) => text.replace(/\r\n?/g, "\n");

// lineAt is the number of the line that a place in a text is on, from 1.
export function lineAt(text: string, at: number): number {
  let n = 1;
  for (let i = text.indexOf("\n"); i >= 0 && i < at; i = text.indexOf("\n", i + 1)) n++;
  return n;
}

// placeOf is where a line starts and ends.
export function placeOf(text: string, line: number): [start: number, end: number] {
  let start = 0;
  for (let n = 1; n < line; n++) {
    const next = text.indexOf("\n", start);
    if (next < 0) break;
    start = next + 1;
  }
  const end = text.indexOf("\n", start);
  return [start, end < 0 ? text.length : end];
}

// lineOf is the first line that has a word and nothing else but a category, or
// 0.
export const lineOf = (text: string, word: string) => text.split("\n").findIndex((l) => l.split("\t")[0].trim() === word.trim()) + 1;

// find is where a text comes next after a place, whatever its case, starting
// over at the end, or -1.
export function find(text: string, sought: string, after: number): number {
  const re = new RegExp(sought.replace(/[\\^$.*+?()[\]{}|]/g, "\\$&"), "gi");
  re.lastIndex = after;
  return (re.exec(text) ?? (after > 0 ? new RegExp(re.source, "i").exec(text) : null))?.index ?? -1;
}
