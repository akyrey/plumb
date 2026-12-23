<script lang="ts">
  // The virtualised results grid, shared by query results and Live Tail.
  // Clicking a value opens the value menu (filter, exclude, group by…);
  // clicking a row selects it so the parent can show its detail.
  import { session } from '../lib/session.svelte';
  import { parseTimestamp } from '../lib/timeline';
  import { sourceColorClass } from '../lib/sourceColors';
  import { sourceLabel } from '../lib/sourceLabel';
  import { menuScope } from '../lib/tailMenu';
  import { cellValue, columnLayout, gridTemplate, SOURCE, TIMESTAMP, type DisplayRow } from '../lib/results';

  const ROW_HEIGHT = 26;
  const OVERSCAN = 10;

  interface Props {
    rows: DisplayRow[];
    columns: string[];
    /** Rows are raw entries (vs. aggregated rows, which follow-ups and "show entries" need). */
    entries: boolean;
    /** Columns the query groups by, highlighted in the header. */
    groupCols?: string[];
    selected: number | null;
    onselect: (index: number) => void;
    /** Scroll back to the top whenever this changes. */
    resetKey?: unknown;
    testid?: string;
  }
  let { rows, columns, entries, groupCols = [], selected, onselect, resetKey, testid = 'results-table' }: Props = $props();

  let scroller: HTMLDivElement | undefined = $state();
  const scoped = menuScope();
  // Data rows are absolutely positioned (virtualised), so they cannot size their
  // grid from content without drifting from the header: they copy its width.
  let headWidth = $state(0);
  let scrollTop = $state(0);
  let viewport = $state(500);
  const first = $derived(Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN));
  const visible = $derived(rows.slice(first, first + Math.ceil(viewport / ROW_HEIGHT) + OVERSCAN * 2));

  $effect(() => {
    void resetKey;
    if (scroller) scroller.scrollTop = 0;
  });

  // Bring a selected row that is out of view (e.g. one picked by the code) to the middle.
  $effect(() => {
    if (selected === null || !scroller) return;
    const top = ROW_HEIGHT + selected * ROW_HEIGHT; // below the sticky header row
    const { scrollTop: from, clientHeight } = scroller;
    if (top >= from + ROW_HEIGHT && top + ROW_HEIGHT <= from + clientHeight) return;
    scroller.scrollTop = Math.max(0, top - (clientHeight - ROW_HEIGHT) / 2);
  });

  const sourceText = (name: string) => sourceLabel(session.cfg.sources, name);
  const shownValue = (row: DisplayRow, col: string) => (col === SOURCE ? sourceText(row.source) : cellValue(row, col));
  const colLayout = $derived(columnLayout(rows, columns, shownValue));
  const template = $derived(gridTemplate(colLayout));

  function openMenu(e: MouseEvent, row: DisplayRow, col: string) {
    e.stopPropagation();
    const value = cellValue(row, col);
    if (col === TIMESTAMP || col === SOURCE) {
      onselect(row.index);
      return;
    }
    session.menu = scoped({ x: e.clientX, y: e.clientY, path: col, value, source: row.source || undefined, row: entries ? undefined : row.raw, at: parseTimestamp(row.raw[TIMESTAMP]) });
  }
</script>

<div
  class="table"
  bind:this={scroller}
  bind:clientHeight={viewport}
  onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
  data-testid={testid}
>
  <div class="row head" style:grid-template-columns={template} bind:offsetWidth={headWidth}>
    {#each columns as col, c (col)}
      <div class="cell" title={col} class:group={groupCols.includes(col)} class:num={colLayout[c]?.numeric}>{col}</div>
    {/each}
  </div>
  <div class="spacer-rows" style:height="{rows.length * ROW_HEIGHT}px">
    {#each visible as row (row.index)}
      <div
        class="row"
        class:selected={selected === row.index}
        style:grid-template-columns={template}
        style:top="{row.index * ROW_HEIGHT}px"
        style:width={headWidth ? `${headWidth}px` : undefined}
        onclick={() => onselect(row.index)}
        onkeydown={(e) => e.key === 'Enter' && onselect(row.index)}
        role="row"
        tabindex="0"
      >
        {#each columns as col, c (col)}
          {@const v = shownValue(row, col)}
          <div class="cell" class:mono={col !== SOURCE} class:num={colLayout[c]?.numeric} title={v}>
            {#if col === SOURCE}
              <span class="src {sourceColorClass(session.cfg.sources, row.source)}">{sourceText(row.source) || '—'}</span>
            {:else}
              <button class="val" onclick={(e) => openMenu(e, row, col)}><span>{v}</span></button>
            {/if}
          </div>
        {/each}
      </div>
    {/each}
  </div>
</div>

<style>
  .table { flex: 1; min-height: 0; overflow: auto; position: relative; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); }
  .row { display: grid; height: 26px; align-items: stretch; border-bottom: 1px solid var(--border); min-width: max-content; width: 100%; }
  .spacer-rows { position: relative; }
  .spacer-rows .row { position: absolute; left: 0; min-width: 0; }
  .row:not(.head):hover { background: var(--panel-2); }
  .row.selected { background: var(--accent-soft); }
  .head { position: sticky; top: 0; z-index: 2; background: var(--panel-2); font-weight: 600; font-size: 12px; }
  .head .group { color: var(--accent); }
  .cell { padding: 0 8px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; min-width: 0; line-height: 25px; }
  .cell.num { text-align: right; font-variant-numeric: tabular-nums; }
  .val { all: unset; cursor: pointer; display: inline-block; max-width: 100%; vertical-align: top; line-height: inherit; }
  .val span { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .val:hover { color: var(--accent); text-decoration: underline; }
</style>
