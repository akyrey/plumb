// Values clicked inside Live Tail (facets, table, entry detail) open the value
// menu with local Show only / Hide actions (D56). Live Tail provides the handler
// through Svelte context, so the same components elsewhere are unchanged.

import { getContext, setContext } from 'svelte';
import type { MenuTarget } from './session.svelte';
import type { TailFilterOp } from './tailFilters';

export type LocalFilterHandler = (path: string, value: string, op: TailFilterOp, source?: string) => void;

const KEY = Symbol('live-tail-local-filter');

/** Called by Live Tail during its initialisation. */
export function provideLocalFilter(handler: LocalFilterHandler): void {
  setContext(KEY, handler);
}

/**
 * Called during a component's initialisation: returns how to build its menu
 * targets. Inside Live Tail they carry the local action; elsewhere they are unchanged.
 */
export function menuScope(): (t: MenuTarget) => MenuTarget {
  const handler = getContext<LocalFilterHandler | undefined>(KEY);
  if (!handler) return (t) => t;
  return (t) => ({ ...t, local: (op) => handler(t.path, t.value, op, t.source) });
}
