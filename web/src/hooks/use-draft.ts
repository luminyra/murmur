import { useState } from "react";

// Saved is a setting as murmur has it, at a revision.
export interface Saved<T> {
  value: T;
  revision: string;
}

const alike = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

// useDraft keeps what is typed apart from what is saved, which is read again
// while somebody types. What nobody touched follows. What was typed stays, with
// the revision that it was typed on, so that a save on top of somebody else's
// is refused and not lost on either side.
export function useDraft<T>(saved: Saved<T>, same: (a: T, b: T) => boolean = alike) {
  const [base, setBase] = useState(saved);
  const [value, setValue] = useState(saved.value);
  // epoch counts how often the value was set from what is saved, for a field
  // that keeps its text itself.
  const [epoch, setEpoch] = useState(0);
  const dirty = !same(value, base.value);
  const newer = saved.revision !== base.revision;
  if (newer && (!dirty || same(saved.value, base.value) || same(saved.value, value))) {
    setBase(saved);
    if (!dirty && !same(saved.value, value)) {
      setValue(saved.value);
      setEpoch(epoch + 1);
    }
  }
  const take = (next: Saved<T>) => {
    setBase(next);
    setValue(next.value);
    setEpoch((n) => n + 1);
  };
  return {
    value,
    set: setValue,
    dirty,
    epoch,
    revision: base.revision,
    // clash says that somebody else changed what is being typed.
    clash: newer && dirty && !same(saved.value, base.value) && !same(saved.value, value),
    // take puts what is saved in the place of what was typed, and keep leaves
    // what was typed, to be saved over it.
    take,
    keep: setBase,
    reset: () => take(base),
    // done takes over what murmur made of a save, unless more was typed since.
    done: (next: Saved<T>, sent: T) => {
      setBase(next);
      setValue((now) => (same(now, sent) ? next.value : now));
    },
  };
}

export type Draft<T> = ReturnType<typeof useDraft<T>>;
