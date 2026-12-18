/**
 * Pure model of the UI layout: which panels are collapsed and how big the
 * resizable ones are. Persisted in localStorage by layout.svelte.ts.
 */

export type PanelId = 'sidebar' | 'editor' | 'histogram' | 'series' | 'detail' | 'tail' | 'timeline' | 'facets';

export interface SizeSpec {
  /** Pixels; null means "natural size" (only for panels that support it). */
  initial: number | null;
  min: number;
  /** Fraction of the viewport dimension the panel may take at most. */
  maxFraction: number;
}

export const SIZE_SPECS: Record<PanelId, SizeSpec> = {
  sidebar: { initial: 260, min: 160, maxFraction: 0.5 },
  editor: { initial: null, min: 90, maxFraction: 0.7 },
  histogram: { initial: 110, min: 50, maxFraction: 0.5 },
  series: { initial: 160, min: 60, maxFraction: 0.6 },
  detail: { initial: 480, min: 260, maxFraction: 0.75 },
  tail: { initial: 280, min: 100, maxFraction: 0.8 },
  timeline: { initial: 260, min: 80, maxFraction: 0.75 },
  facets: { initial: 240, min: 160, maxFraction: 0.4 },
};

export const PANEL_IDS = Object.keys(SIZE_SPECS) as PanelId[];

export interface LayoutState {
  collapsed: Record<PanelId, boolean>;
  sizes: Record<PanelId, number | null>;
}

export function defaultLayout(): LayoutState {
  const collapsed = {} as Record<PanelId, boolean>;
  const sizes = {} as Record<PanelId, number | null>;
  for (const id of PANEL_IDS) {
    collapsed[id] = false;
    sizes[id] = SIZE_SPECS[id].initial;
  }
  return { collapsed, sizes };
}

/** Clamps a size to the panel's minimum and to a fraction of the viewport dimension. */
export function clampSize(id: PanelId, size: number, viewport: number): number {
  const spec = SIZE_SPECS[id];
  const max = Math.max(spec.min, Math.floor(viewport * spec.maxFraction));
  return Math.round(Math.min(max, Math.max(spec.min, size)));
}

/** Reads a stored layout, ignoring anything unknown or malformed. */
export function parseLayout(raw: string | null): LayoutState {
  const out = defaultLayout();
  if (!raw) return out;
  let data: unknown;
  try {
    data = JSON.parse(raw);
  } catch {
    return out;
  }
  if (!data || typeof data !== 'object') return out;
  const { collapsed, sizes } = data as Partial<Record<'collapsed' | 'sizes', Record<string, unknown>>>;
  for (const id of PANEL_IDS) {
    if (collapsed && typeof collapsed[id] === 'boolean') out.collapsed[id] = collapsed[id] as boolean;
    const size = sizes?.[id];
    if (typeof size === 'number' && Number.isFinite(size) && size >= SIZE_SPECS[id].min) out.sizes[id] = Math.round(size);
  }
  return out;
}

export function withCollapsed(state: LayoutState, id: PanelId, value: boolean): LayoutState {
  return { ...state, collapsed: { ...state.collapsed, [id]: value } };
}

export function withSize(state: LayoutState, id: PanelId, size: number | null): LayoutState {
  return { ...state, sizes: { ...state.sizes, [id]: size } };
}

/** Size after dragging a splitter by delta pixels; invert for panels that grow towards the pointer's origin. */
export function dragSize(id: PanelId, start: number, delta: number, invert: boolean, viewport: number): number {
  return clampSize(id, start + (invert ? -delta : delta), viewport);
}
