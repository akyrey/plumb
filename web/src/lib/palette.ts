// The command palette (⌘K): what a typed or pasted text can open. Pure, so
// the component only renders the items and carries out their actions.
import type { CanonicalField, ConfigSummary, Filter, HistoryEntry, SavedTrail } from './types';
import { describeFilter } from './trail';

/** Items shown per group, so one long list doesn't push the others away. */
export const MAX_PER_GROUP = 8;
/** Longer input is a query being typed, not a value to look up. */
const MAX_VALUE_LENGTH = 200;

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const INT_RE = /^-?\d+$/;

export type PaletteGroup = 'Find' | 'Views' | 'Saved Queries' | 'Trails' | 'History';

export type PaletteAction =
  | { kind: 'view'; view: 'blank' | 'board' | 'jobs' }
  | { kind: 'saved'; queryId: string }
  | { kind: 'trail'; encoded: string }
  | { kind: 'find'; filter: Filter; timeline: boolean }
  | { kind: 'profile'; field: string; value: string };

export interface PaletteItem {
  key: string;
  group: PaletteGroup;
  label: string;
  hint?: string;
  action: PaletteAction;
}

export interface PaletteSources {
  cfg: ConfigSummary;
  favourites: string[];
  trails: SavedTrail[];
  history: HistoryEntry[];
}

export type ValueKind = 'uuid' | 'int' | 'text';

/** What kind of value the input is, or null when it isn't a single value. */
export function valueKind(input: string): ValueKind | null {
  const v = input.trim();
  if (!v || /\s/.test(v) || v.length > MAX_VALUE_LENGTH) return null;
  if (UUID_RE.test(v)) return 'uuid';
  return INT_RE.test(v) ? 'int' : 'text';
}

/** Every word of the query appears somewhere in the haystack, ignoring case. */
function matches(query: string, ...haystack: (string | undefined)[]): boolean {
  const hay = haystack.filter(Boolean).join(' ').toLowerCase();
  return query.toLowerCase().split(/\s+/).filter(Boolean).every((w) => hay.includes(w));
}

function viewItems(q: string, cfg: ConfigSummary): PaletteItem[] {
  const views: PaletteItem[] = [
    { key: 'view:blank', group: 'Views', label: 'New query', hint: 'Empty ad-hoc query in a new tab', action: { kind: 'view', view: 'blank' } },
  ];
  if (cfg.board) {
    views.push({ key: 'view:board', group: 'Views', label: cfg.board.name || 'Endpoint health board', hint: 'Board', action: { kind: 'view', view: 'board' } });
  }
  if (cfg.timeline?.jobs) {
    views.push({ key: 'view:jobs', group: 'Views', label: 'Jobs explorer', hint: 'Runs, failures and stuck Jobs', action: { kind: 'view', view: 'jobs' } });
  }
  return views.filter((v) => matches(q, v.label, v.hint));
}

function savedItems(q: string, { cfg, favourites }: PaletteSources): PaletteItem[] {
  const favs = new Set(favourites);
  return cfg.queries
    .filter((s) => matches(q, s.name, s.id, ...(s.tags ?? [])))
    .toSorted((a, b) => Number(favs.has(b.id)) - Number(favs.has(a.id)) || a.name.localeCompare(b.name))
    .slice(0, MAX_PER_GROUP)
    .map((s) => ({
      key: `saved:${s.id}`,
      group: 'Saved Queries',
      label: s.name,
      hint: s.tags?.join(' · '),
      action: { kind: 'saved', queryId: s.id },
    }));
}

function when(iso: string): string {
  return new Date(iso).toLocaleString();
}

function trailItems(q: string, trails: SavedTrail[]): PaletteItem[] {
  return trails
    .filter((t) => matches(q, t.name))
    .slice(0, MAX_PER_GROUP)
    .map((t) => ({ key: `trail:${t.id}`, group: 'Trails', label: t.name, hint: when(t.createdAt), action: { kind: 'trail', encoded: t.trail } }));
}

function historyItems(q: string, history: HistoryEntry[]): PaletteItem[] {
  return history
    .filter((h) => matches(q, h.title, h.environment))
    .slice(0, MAX_PER_GROUP)
    .map((h) => ({
      key: `history:${h.id}`,
      group: 'History',
      label: h.title,
      hint: `${h.environment} · ${when(h.createdAt)}`,
      action: { kind: 'trail', encoded: h.trail },
    }));
}

/** The value as the field stores it, or null when the field can't hold it. */
function fieldValue(f: CanonicalField, value: string, kind: ValueKind): string | null {
  if (f.composite || !f.paths || !Object.keys(f.paths).length) return null;
  if (f.type === 'int') return kind === 'int' ? value : null;
  if (f.type === 'enum') return f.values?.find((v) => v.toLowerCase() === value.toLowerCase()) ?? null;
  return value;
}

function findItem(cfg: ConfigSummary, filter: Filter, timeline: boolean, label?: string): PaletteItem {
  return {
    key: `find:${filter.field}:${timeline}`,
    group: 'Find',
    label: label ?? describeFilter(cfg, filter),
    hint: timeline ? 'Request Timeline in a new tab' : 'Entries from every Log Source in a new tab',
    action: { kind: 'find', filter, timeline },
  };
}

/**
 * Ways to look a value up: as a Request, a Job, then every Canonical Field
 * that can hold it. A number goes to the integer fields first: "35" is far
 * more likely an account id or a Status than a request id.
 */
function findItems(cfg: ConfigSummary, value: string, kind: ValueKind): PaletteItem[] {
  const request: PaletteItem[] = [];
  const reqField = cfg.canonicalFields[cfg.requestIdField];
  if (reqField && fieldValue(reqField, value, kind) !== null) {
    request.push(findItem(cfg, { field: cfg.requestIdField, op: 'eq', values: [value] }, true, `Timeline of Request ${value}`));
  }
  const jobId = cfg.timeline?.jobs?.id;
  if (jobId && kind !== 'int') {
    request.push(findItem(cfg, { field: jobId, raw: true, op: 'eq', values: [value] }, false, `Entries of Job ${value}`));
  }
  const byField = (int: boolean) =>
    Object.entries(cfg.canonicalFields)
      .filter(([name, f]) => name !== cfg.requestIdField && (f.type === 'int') === int)
      // The server sends fields as a JSON object (keys sorted): order by label for a stable list.
      .toSorted(([a, fa], [b, fb]) => (fa.label ?? a).localeCompare(fb.label ?? b))
      .flatMap(([name, f]) => {
        const v = fieldValue(f, value, kind);
        return v === null ? [] : [findItem(cfg, { field: name, op: 'eq', values: [v] }, false)];
      });
  const profiles = profileItems(cfg, value, kind);
  return kind === 'int' ? [...byField(true), ...profiles, ...request, ...byField(false)] : [...request, ...byField(false), ...profiles];
}

/**
 * Profiles (D55) the value can open: of the profiled fields of its kind, a
 * number for integer fields (an account id), text for the others (an API key).
 */
function profileItems(cfg: ConfigSummary, value: string, kind: ValueKind): PaletteItem[] {
  if (kind === 'uuid') return [];
  return (cfg.profiles?.fields ?? []).flatMap((name) => {
    const f = cfg.canonicalFields[name];
    if (!f || (f.type === 'int') !== (kind === 'int') || fieldValue(f, value, kind) === null) return [];
    const label = f.label ?? name;
    return [{ key: `profile:${name}`, group: 'Find', label: `Profile of ${label} ${value}`, hint: `${label} profile in a new tab`, action: { kind: 'profile', field: name, value } }];
  });
}

/**
 * Everything the input can open, in display order. A UUID or a number is
 * most likely pasted to be looked up, so what to find comes first; for other
 * words the names they match come first.
 */
export function paletteItems(input: string, src: PaletteSources): PaletteItem[] {
  const q = input.trim();
  const named = [...viewItems(q, src.cfg), ...savedItems(q, src), ...trailItems(q, src.trails), ...historyItems(q, src.history)];
  const kind = valueKind(q);
  if (!kind) return named;
  const found = findItems(src.cfg, q, kind);
  return kind === 'text' ? [...named, ...found] : [...found, ...named];
}
