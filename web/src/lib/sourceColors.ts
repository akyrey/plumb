// Log Source colors (--src-1 … in app.css). A source's color comes from its
// name, so reordering sources never changes it and adding one rarely does:
// when two names land on the same color, the one later in name order takes
// the next free color. Entries no Log Source matches are grey.

/** Mirrors the --src-N colors in app.css. */
export const SOURCE_COLOR_COUNT = 8;

type Sources = readonly { name: string }[];

/** FNV-1a: a small, stable string hash. */
function hash(s: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return h >>> 0;
}

function assignSlots(sources: Sources): Map<string, number> {
  const slots = new Map<string, number>();
  let used = new Set<number>();
  const names = sources.map((s) => s.name).toSorted();
  for (const name of names) {
    if (used.size === SOURCE_COLOR_COUNT) used = new Set(); // more sources than colors: start sharing
    let slot = hash(name) % SOURCE_COLOR_COUNT;
    while (used.has(slot)) slot = (slot + 1) % SOURCE_COLOR_COUNT;
    used.add(slot);
    slots.set(name, slot);
  }
  return slots;
}

// Tables ask once per row: work the colors out once per sources list.
const cache = new WeakMap<Sources, Map<string, number>>();

export function sourceColorClass(sources: Sources, name: string | undefined): string {
  let slots = cache.get(sources);
  if (!slots) {
    slots = assignSlots(sources);
    cache.set(sources, slots);
  }
  const slot = name === undefined ? undefined : slots.get(name);
  return slot === undefined ? 'src-other' : `src-c${slot + 1}`;
}
