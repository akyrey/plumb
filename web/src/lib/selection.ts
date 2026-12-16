// A multi-selection where an empty list means "all": used by the pickers for
// Apps and Log Sources.

export interface PickerItem {
  name: string;
  label: string;
  /** A second line under the label, e.g. the log group. */
  detail?: string;
  /** Extra class for the label, e.g. src-access for the source color. */
  cls?: string;
}

/** Names that can be shown by label before the summary switches to a count. */
const MAX_NAMED = 2;

export function isChecked(selected: string[], name: string): boolean {
  return selected.length === 0 || selected.includes(name);
}

/** The selection with name flipped, [] when that selects everything, or null when it would select nothing. */
export function toggled(all: string[], selected: string[], name: string): string[] | null {
  const current = selected.length === 0 ? all : selected;
  const next = current.includes(name) ? current.filter((n) => n !== name) : [...current, name];
  if (next.length === 0) return null;
  return all.every((n) => next.includes(n)) ? [] : all.filter((n) => next.includes(n));
}

export function selectionSummary(items: PickerItem[], selected: string[], noun: string): string {
  if (selected.length === 0) return `All ${noun} (${items.length})`;
  if (selected.length > MAX_NAMED) return `${selected.length} of ${items.length} ${noun}`;
  const known = items.filter((i) => selected.includes(i.name)).map((i) => i.label);
  const unknown = selected.filter((n) => !items.some((i) => i.name === n));
  return [...known, ...unknown].join(', ');
}
