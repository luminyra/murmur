import type { Case } from "./api";

// murmur lists cases by their newest report alone. Which has waited longest is
// known only once every open case was read: queueSize are read at once, and
// with more than that it is the longest waiting of those reported last.
export const queueSize = 100;

export interface Queue {
  // cases has the one that has waited longest first.
  cases: Case[];
  // whole says that these are all the open ones.
  whole: boolean;
}

export const queue = (newest: Case[], more: boolean): Queue => ({ cases: [...newest].sort((a, b) => Date.parse(a.firstReportTime) - Date.parse(b.firstReportTime)), whole: !more });
