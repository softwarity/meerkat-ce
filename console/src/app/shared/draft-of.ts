import { linkedSignal, WritableSignal } from '@angular/core';

// A field of a drawer that reads its object again when the live channel says
// it moved: starts on the stored value, takes what is typed, and KEEPS what is
// typed while the stored value it started from has not changed.
//
// A plain linkedSignal follows the object, and a reload hands over a new
// object every time, equal or not: somebody ticking a role on another group
// emptied the description being typed in this one. Here the stored VALUE is
// the source, so a reload that brings the same value changes nothing, and one
// that brings another (somebody else saved this very field, or this drawer's
// own save came back) shows it.
export function draftOf<T>(stored: () => T): WritableSignal<T> {
  return linkedSignal<string, T>({
    source: () => JSON.stringify(stored()),
    computation: (now, previous) => (previous && previous.source === now ? previous.value : (JSON.parse(now) as T)),
  });
}
