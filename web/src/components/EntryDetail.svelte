<script lang="ts">
  // The side panel with one row of a DataTable as a JSON tree, resizable.
  import { session } from '../lib/session.svelte';
  import { sourceColorClass } from '../lib/sourceColors';
  import { layout } from '../lib/layout.svelte';
  import { TIMESTAMP, type DisplayRow } from '../lib/results';
  import { parseTimestamp } from '../lib/timeline';
  import JsonTree from './JsonTree.svelte';
  import Splitter from './Splitter.svelte';

  interface Props {
    row: DisplayRow;
    /** The row is a raw entry (vs. an aggregated row). */
    entries: boolean;
    title: string;
    onclose: () => void;
    /** Offered for aggregated rows: list the entries behind the row. */
    onshowentries?: (row: DisplayRow) => void;
  }
  let { row, entries, title, onclose, onshowentries }: Props = $props();

  let el: HTMLElement | undefined = $state();

  async function copy() {
    try {
      await navigator.clipboard.writeText(JSON.stringify(row.entry ?? row.raw, null, 2));
      session.notify('Entry copied as JSON');
    } catch {
      session.notify('Could not access the clipboard', 'error');
    }
  }
</script>

<Splitter panel="detail" axis="x" invert label="Resize entry detail" measure={() => el?.offsetWidth ?? 480} />
<aside class="detail" data-testid="detail" bind:this={el} style:width="{layout.size('detail') ?? 480}px">
  <div class="detail-head">
    <strong>{title}</strong>
    {#if row.source}<span class="src {sourceColorClass(session.cfg.sources, row.source)}">{row.source}</span>{/if}
    <span class="spacer"></span>
    <button class="ghost" onclick={copy}>Copy JSON</button>
    <button class="ghost" aria-label="Close" onclick={onclose}>✕</button>
  </div>
  {#if !entries && onshowentries}
    <button class="primary drill" onclick={() => onshowentries(row)}>Show entries for this row →</button>
  {/if}
  <JsonTree value={row.entry ?? row.raw} source={row.source || undefined} row={entries ? undefined : row.raw} at={parseTimestamp(row.raw[TIMESTAMP])} />
</aside>

<style>
  .detail {
    flex-shrink: 0; max-width: 75%; overflow: auto; background: var(--panel); border: 1px solid var(--border);
    border-radius: var(--radius); padding: 8px 10px;
  }
  .detail-head { display: flex; gap: 8px; align-items: center; position: sticky; top: -8px; background: var(--panel); padding: 4px 0; }
  .spacer { flex: 1; }
  .drill { margin: 6px 0; }
</style>
