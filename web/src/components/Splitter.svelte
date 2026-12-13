<script lang="ts">
  import { dragSize, SIZE_SPECS, type PanelId } from '../lib/layout';
  import { layout } from '../lib/layout.svelte';

  interface Props {
    panel: PanelId;
    /** 'x' resizes widths (vertical bar), 'y' resizes heights (horizontal bar). */
    axis: 'x' | 'y';
    /** True when the panel sits after the splitter, so dragging towards it shrinks it. */
    invert?: boolean;
    /** Current rendered size in px, used when the stored size is "natural" (null). */
    measure: () => number;
    label: string;
  }
  let { panel, axis, invert = false, measure, label }: Props = $props();

  const KEY_STEP = 20;
  let dragging = $state(false);
  let origin = 0;
  let start = 0;

  const viewport = () => (axis === 'x' ? window.innerWidth : window.innerHeight);
  const current = () => layout.size(panel) ?? measure();

  function onDown(e: PointerEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    dragging = true;
    origin = axis === 'x' ? e.clientX : e.clientY;
    start = current();
  }

  function onMove(e: PointerEvent) {
    if (!dragging) return;
    const delta = (axis === 'x' ? e.clientX : e.clientY) - origin;
    layout.setSize(panel, dragSize(panel, start, delta, invert, viewport()));
  }

  function onUp(e: PointerEvent) {
    if (!dragging) return;
    dragging = false;
    (e.currentTarget as HTMLElement).releasePointerCapture(e.pointerId);
  }

  function onKey(e: KeyboardEvent) {
    const grow = axis === 'x' ? 'ArrowRight' : 'ArrowDown';
    const shrink = axis === 'x' ? 'ArrowLeft' : 'ArrowUp';
    if (e.key === grow || e.key === shrink) {
      e.preventDefault();
      const delta = e.key === grow ? KEY_STEP : -KEY_STEP;
      layout.setSize(panel, dragSize(panel, current(), delta, invert, viewport()));
    } else if (e.key === 'Enter' || e.key === 'Home') {
      e.preventDefault();
      layout.setSize(panel, SIZE_SPECS[panel].initial);
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  class="splitter {axis}"
  class:dragging
  role="separator"
  aria-orientation={axis === 'x' ? 'vertical' : 'horizontal'}
  aria-label={label}
  aria-valuenow={layout.size(panel) ?? undefined}
  aria-valuemin={SIZE_SPECS[panel].min}
  tabindex="0"
  title="{label}: drag to resize, double-click to reset"
  data-testid="splitter-{panel}"
  onpointerdown={onDown}
  onpointermove={onMove}
  onpointerup={onUp}
  onpointercancel={onUp}
  ondblclick={() => layout.setSize(panel, SIZE_SPECS[panel].initial)}
  onkeydown={onKey}
></div>

<style>
  .splitter { flex-shrink: 0; position: relative; touch-action: none; z-index: 3; }
  .splitter.y { height: 8px; margin: -4px 0; cursor: row-resize; }
  .splitter.x { width: 8px; margin: 0 -4px; cursor: col-resize; align-self: stretch; }
  .splitter::after { content: ''; position: absolute; border-radius: 2px; background: transparent; transition: background 0.12s; }
  .splitter.y::after { left: 0; right: 0; top: 3px; height: 2px; }
  .splitter.x::after { top: 0; bottom: 0; left: 3px; width: 2px; }
  .splitter:hover::after, .splitter:focus-visible::after, .splitter.dragging::after { background: var(--accent); }
  .splitter:focus-visible { outline: none; }
</style>
