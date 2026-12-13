<script lang="ts">
  import type { PanelId } from '../lib/layout';
  import { layout } from '../lib/layout.svelte';

  interface Props {
    panel: PanelId;
    /** Human name used in the accessible label, e.g. "query editor". */
    name: string;
    /** Arrow direction when expanded: 'down' for stacked panels, 'left' for the sidebar. */
    direction?: 'down' | 'left';
  }
  let { panel, name, direction = 'down' }: Props = $props();

  const collapsed = $derived(layout.collapsed(panel));
  const glyph = $derived(direction === 'left' ? (collapsed ? '»' : '«') : collapsed ? '▸' : '▾');
</script>

<button
  class="ghost collapse"
  aria-expanded={!collapsed}
  aria-label="{collapsed ? 'Expand' : 'Collapse'} {name}"
  title="{collapsed ? 'Expand' : 'Collapse'} {name}"
  data-testid="collapse-{panel}"
  onclick={() => layout.toggle(panel)}>{glyph}</button
>

<style>
  .collapse { padding: 0 6px; line-height: 1.3; color: var(--muted); font-size: 14px; }
  .collapse:hover { color: var(--text); }
</style>
