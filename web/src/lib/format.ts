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

const spans = [["day", 86_400], ["hour", 3600], ["minute", 60], ["second", 1]] as const;
export type Unit = (typeof spans)[number][0];
export const units = Object.fromEntries(spans) as Record<Unit, number>;

// inUnits writes a time in the largest unit of which it is a whole number.
export function inUnits(seconds: number): { count: number; unit: Unit } {
  const [unit, size] = spans.find(([, size]) => seconds % size === 0) ?? spans[3];
  return { count: seconds / size, unit };
}

// duration words a time, such as 1 hour.
export function duration(seconds: number): string {
  const { count: n, unit } = inUnits(seconds);
  return new Intl.NumberFormat(localeOf(), { style: "unit", unit, unitDisplay: "long" }).format(n);
}

// size words a number of bytes, of which 1024 are a kilobyte.
export function size(bytes: number): string {
  const [unit, by] = bytes >= 1 << 20 ? ["megabyte", 1 << 20] : bytes >= 1024 ? ["kilobyte", 1024] : ["byte", 1];
  return new Intl.NumberFormat(localeOf(), { style: "unit", unit: unit as string, unitDisplay: unit === "byte" ? "long" : "short", maximumFractionDigits: 1 }).format(bytes / (by as number));
}
