// Folders of Saved Queries in the sidebar. They exist only in the names:
// "SSO/title-1" is shown as "title-1" in the folder "SSO". Pure.
import type { SavedQuery } from './types';

export interface QueryLeaf {
  /** The name without its folders. */
  label: string;
  query: SavedQuery;
}

export interface QueryLevel {
  folders: QueryFolder[];
  queries: QueryLeaf[];
}

export interface QueryFolder extends QueryLevel {
  name: string;
  /** Names from the top folder down, joined with "/". */
  path: string;
  /** Queries in the folder and the folders below it. */
  count: number;
}

interface Placed extends QueryLeaf {
  folders: string[];
}

/**
 * Splits a name at its slashes: "SSO/title" or "SSO / title". A slash at the
 * start of a word begins a URL path ("Errors on /v1/users"), so the title
 * runs from there to the end.
 */
export function folderPath(name: string): { folders: string[]; label: string } {
  const m = /^([^/]*[^/\s])(?:\/|\s+\/\s+)(?=\S)(.*)$/.exec(name.trim());
  if (!m) return { folders: [], label: name.trim() };
  const rest = folderPath(m[2]);
  return { folders: [m[1].trim(), ...rest.folders], label: rest.label };
}

function level(placed: Placed[], parent: string[]): QueryLevel {
  const depth = parent.length;
  const names = [...new Set(placed.filter((p) => p.folders.length > depth).map((p) => p.folders[depth]))];
  return {
    folders: names
      .toSorted((a, b) => a.localeCompare(b))
      .map((name) => {
        const inside = placed.filter((p) => p.folders[depth] === name);
        const path = [...parent, name];
        return { name, path: path.join('/'), count: inside.length, ...level(inside, path) };
      }),
    queries: placed
      .filter((p) => p.folders.length === depth)
      .map(({ label, query }) => ({ label, query }))
      .toSorted((a, b) => a.label.localeCompare(b.label)),
  };
}

/** The queries as nested folders, each level sorted by name. */
export function queryTree(queries: SavedQuery[]): QueryLevel {
  return level(queries.map((query) => ({ query, ...folderPath(query.name) })), []);
}

/** The closed folders after opening or closing the one at path. */
export function toggled(closed: string[], path: string): string[] {
  return closed.includes(path) ? closed.filter((p) => p !== path) : [...closed, path];
}

/** Reads the stored closed folders; anything unreadable means all are open. */
export function parseClosed(raw: string | null): string[] {
  try {
    const v: unknown = JSON.parse(raw ?? '[]');
    return Array.isArray(v) ? v.filter((p): p is string => typeof p === 'string') : [];
  } catch {
    return [];
  }
}
