// Editing the Log Sources of the team config: the form edits drafts (one
// row per match condition) and turns them back into Log Sources on save.

export interface LogSourceMatch {
  equals?: Record<string, string>;
  prefix?: Record<string, string>;
  regex?: Record<string, string>;
  present?: string[];
}

export interface LogSource {
  name: string;
  label?: string;
  match: LogSourceMatch;
  defaultColumns?: string[];
}

/** Tests comparing a field with a value. */
type ValueKind = 'equals' | 'prefix' | 'regex';
export type ConditionKind = ValueKind | 'present';

export interface Condition {
  kind: ConditionKind;
  path: string;
  /** Unused for present. */
  value: string;
}

export interface SourceDraft {
  name: string;
  label: string;
  conditions: Condition[];
  /** Default columns, comma separated. */
  columns: string;
  /** In plumb.yaml already: its name is fixed (queries and Canonical Fields use it). */
  saved: boolean;
}

export const CONDITION_LABELS: Record<ConditionKind, string> = {
  equals: 'equals',
  prefix: 'starts with',
  regex: 'matches regex',
  present: 'is present',
};

/** Mirrors config.nameRE. */
const SOURCE_NAME = /^[a-z][a-z0-9_-]*$/;

export function draftOf(s: LogSource, saved: boolean): SourceDraft {
  const pairs = (kind: ValueKind): Condition[] =>
    Object.entries(s.match[kind] ?? {}).map(([path, value]) => ({ kind, path, value }));
  return {
    name: s.name,
    label: s.label ?? '',
    conditions: [
      ...pairs('equals'),
      ...pairs('prefix'),
      ...pairs('regex'),
      ...(s.match.present ?? []).map((path): Condition => ({ kind: 'present', path, value: '' })),
    ],
    columns: (s.defaultColumns ?? []).join(', '),
    saved,
  };
}

export function logSourceOf(d: SourceDraft): LogSource {
  const pairs = (kind: ValueKind) => {
    const entries = d.conditions.filter((c) => c.kind === kind).map((c) => [c.path.trim(), c.value] as const);
    return entries.length ? Object.fromEntries(entries) : undefined;
  };
  const present = d.conditions.filter((c) => c.kind === 'present').map((c) => c.path.trim());
  const match: LogSourceMatch = {
    ...(pairs('equals') && { equals: pairs('equals') }),
    ...(pairs('prefix') && { prefix: pairs('prefix') }),
    ...(pairs('regex') && { regex: pairs('regex') }),
    ...(present.length && { present }),
  };
  const columns = d.columns.split(',').map((c) => c.trim()).filter(Boolean);
  const label = d.label.trim();
  return {
    name: d.name.trim(),
    ...(label && { label }),
    match,
    ...(columns.length && { defaultColumns: columns }),
  };
}

export function addedSource(list: SourceDraft[], name: string): SourceDraft[] {
  const fresh: SourceDraft = { name: name.trim(), label: '', conditions: [{ kind: 'equals', path: '', value: '' }], columns: '', saved: false };
  return [...list, fresh];
}

/** Returns list with the source at index moved by delta (the same list when it can't move). */
export function movedSource(list: SourceDraft[], index: number, delta: -1 | 1): SourceDraft[] {
  const to = index + delta;
  if (to < 0 || to >= list.length) return list;
  const out = [...list];
  [out[index], out[to]] = [out[to], out[index]];
  return out;
}

/** Why name cannot be added as a Log Source, or null when it can. */
export function sourceNameProblem(name: string, existing: string[]): string | null {
  const n = name.trim();
  if (!n) return 'Enter a name for the Log Source, e.g. jobs.';
  if (!SOURCE_NAME.test(n)) return 'Use lowercase letters, digits, - or _, starting with a letter.';
  if (existing.includes(n)) return `"${n}" is already a Log Source.`;
  return null;
}

function draftProblems(d: SourceDraft): string[] {
  if (!d.conditions.length) return [`${d.name}: add at least one condition.`];
  if (d.conditions.some((c) => !c.path.trim())) return [`${d.name}: every condition needs a field.`];
  const out: string[] = [];
  const seen = new Set<string>();
  for (const c of d.conditions) {
    const key = `${c.kind}:${c.path.trim()}`;
    if (seen.has(key)) out.push(`${d.name}: ${c.path.trim()} is tested twice with "${CONDITION_LABELS[c.kind]}".`);
    seen.add(key);
    if ((c.kind === 'prefix' || c.kind === 'regex') && !c.value) out.push(`${d.name}: "${CONDITION_LABELS[c.kind]}" needs a value (${c.path.trim()}).`);
  }
  return out;
}

/** Problems the form can spot before asking the server, which checks everything. */
export function draftsProblems(list: SourceDraft[]): string[] {
  if (!list.length) return ['Define at least one Log Source.'];
  return list.flatMap(draftProblems);
}
