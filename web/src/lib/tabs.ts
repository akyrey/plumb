// Tabs: several Trails open side by side, one of them active. Each tab
// keeps its own Trail (steps and Context), so opening another query never
// discards the investigation in progress. Pure and immutable, like trail.ts.

import { current, decodeTrail, encodeTrail, newId, type Step, type Trail } from './trail';

export interface Tab {
  id: string;
  trail: Trail;
}

export interface Tabs {
  list: Tab[];
  /** Id of the active tab; always one of list. */
  active: string;
}

export function singleTab(trail: Trail): Tabs {
  const tab = { id: newId(), trail };
  return { list: [tab], active: tab.id };
}

export function activeTab(t: Tabs): Tab {
  return t.list.find((tab) => tab.id === t.active) ?? t.list[0];
}

function indexOf(t: Tabs, id: string): number {
  return t.list.findIndex((tab) => tab.id === id);
}

/** Opens trail in a new tab right after the active one and activates it. */
export function openTab(t: Tabs, trail: Trail): Tabs {
  const tab = { id: newId(), trail };
  const at = indexOf(t, t.active) + 1;
  return { list: [...t.list.slice(0, at), tab, ...t.list.slice(at)], active: tab.id };
}

export function switchTab(t: Tabs, id: string): Tabs {
  return indexOf(t, id) < 0 ? t : { ...t, active: id };
}

export function withActiveTrail(t: Tabs, trail: Trail): Tabs {
  return { ...t, list: t.list.map((tab) => (tab.id === t.active ? { ...tab, trail } : tab)) };
}

/**
 * Closes a tab. Closing the active tab activates the one before it (the
 * next one when it was first). Null when it is the only tab: the caller
 * decides what no tabs means.
 */
export function closeTab(t: Tabs, id: string): Tabs | null {
  const index = indexOf(t, id);
  if (index < 0) return t;
  if (t.list.length === 1) return null;
  const list = t.list.filter((tab) => tab.id !== id);
  const active = id === t.active ? list[Math.max(0, index - 1)].id : t.active;
  return { list, active };
}

/** The tab whose Trail holds trail's current step (step ids are unique), if any. */
export function tabFor(t: Tabs, trail: Trail): string | undefined {
  const stepId = current(trail).id;
  return t.list.find((tab) => tab.trail.steps.some((s) => s.id === stepId))?.id;
}

/** The tab opened on a Saved Query, the active one first, if any. */
export function tabForSaved(t: Tabs, queryId: string): string | undefined {
  return [activeTab(t), ...t.list].find((tab) => tab.trail.steps[0]?.queryId === queryId)?.id;
}

/** Renames the steps opened from a Saved Query after it was renamed; steps with a label of their own keep it. */
export function relabelSaved(t: Tabs, queryId: string, from: string, to: string): Tabs {
  const relabel = (s: Step): Step => (s.queryId === queryId && s.label === from ? { ...s, label: to } : s);
  return { ...t, list: t.list.map((tab) => ({ ...tab, trail: { ...tab.trail, steps: tab.trail.steps.map(relabel) } })) };
}

/** A tab is named after the step its Trail started from, such as the Saved Query. */
export function tabLabel(tab: Tab): string {
  return tab.trail.steps[0]?.label ?? 'Query';
}

// ---------------------------------------------------------------- storage

interface StoredTabs {
  list: { id: string; trail: string }[];
  active: string;
}

export function serializeTabs(t: Tabs): string {
  const stored: StoredTabs = { list: t.list.map((tab) => ({ id: tab.id, trail: encodeTrail(tab.trail) })), active: t.active };
  return JSON.stringify(stored);
}

/** Reads tabs saved by serializeTabs, dropping any it cannot read; null when none is left. */
export function parseTabs(raw: string | null): Tabs | null {
  if (!raw) return null;
  let stored: Partial<StoredTabs>;
  try {
    stored = JSON.parse(raw) as Partial<StoredTabs>;
  } catch {
    return null;
  }
  if (!Array.isArray(stored.list)) return null;
  const list: Tab[] = [];
  for (const item of stored.list) {
    const trail = typeof item?.trail === 'string' ? decodeTrail(item.trail) : null;
    if (trail && typeof item.id === 'string') list.push({ id: item.id, trail });
  }
  if (!list.length) return null;
  const active = list.some((tab) => tab.id === stored.active) ? stored.active! : list[0].id;
  return { list, active };
}
