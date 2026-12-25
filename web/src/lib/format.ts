import { localeOf } from "@luminyra/console/lib/format";

export { localeOf as locale, relative, shortDay, time, when } from "@luminyra/console/lib/format";

// int reads a 64-bit number of the API, which is a string.
export const int = (v: string | number | undefined) => Number(v ?? 0);

// murmur counts no further than this, so that no count reads a whole table.
const countedTo = 10_000;

export const count = (n: number) => n.toLocaleString(localeOf());

// upTo writes a number that murmur counts up to a limit: at the limit there may
// be more.
export const upTo = (v: string | number | undefined) => `${count(int(v))}${int(v) >= countedTo ? "+" : ""}`;

// short is an ID in little room: its start and its end, as IDs made at about
// the same time start alike.
export const short = (id: string) => (id.length > 18 ? `${id.slice(0, 8)}…${id.slice(-6)}` : id);
