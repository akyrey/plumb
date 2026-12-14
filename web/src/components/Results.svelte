<script lang="ts">
  import { session } from '../lib/session.svelte';
  import {
    aggregateColumns,
    cellValue,
    columnLayout,
    download,
    gridTemplate,
    entryColumns,
    formatBytes,
    formatCount,
    isEntries,
    prepare,
    SOURCE,
    TIMESTAMP,
    toCSV,
    toJSON,
    type DisplayRow,
  } from '../lib/results';
  import { groupByColumns, isBinColumn } from '../lib/insightsText';
  import { parseInsightsTime } from '../lib/time';
  import Chart from './Chart.svelte';
  import JsonTree from './JsonTree.svelte';
  import CollapseButton from './CollapseButton.svelte';
  import SignIn from './SignIn.svelte';
  import Splitter from './Splitter.svelte';
  import { layout } from '../lib/layout.svelte';

  const ROW_HEIGHT = 26;
  const OVERSCAN = 10;

  const run = $derived(session.run);
  const step = $derived(session.step!);
  const rows = $derived(prepare(run.rows));
  const entries = $derived(isEntries(run.rows));
  const columns = $derived(entries ? entryColumns(session.cfg, rows) : aggregateColumns(run.rows, run.fields));
  const groupCols = $derived(groupByColumns(step.text));
  const binCol = $derived(entries ? undefined : columns.find(isBinColumn));
  const limit = $derived(step.limit ?? 1000);
  const elapsed = $derived(run.startedAt && run.finishedAt ? ((run.finishedAt - run.startedAt) / 1000).toFixed(1) : '');

  // Time series for stats ... by bin(...) results.
  const series = $derived.by(() => {
    if (!binCol || !rows.length) return null;
    const numeric = columns.filter((c) => c !== binCol && rows.every((r) => r.raw[c] === undefined || r.raw[c] === '' || !Number.isNaN(Number(r.raw[c]))));
    const sorted = rows.toSorted((a, b) => parseInsightsTime(a.raw[binCol]) - parseInsightsTime(b.raw[binCol]));
    return {
      xs: sorted.map((r) => parseInsightsTime(r.raw[binCol]) / 1000),
      series: numeric.map((c) => ({ label: c, values: sorted.map((r) => (r.raw[c] === undefined ? null : Number(r.raw[c]))) })),
    };
  });

  let scroller: HTMLDivElement | undefined = $state();
  let detailEl: HTMLElement | undefined = $state();
  // Data rows are absolutely positioned (virtualised), so they cannot size their
  // grid from content without drifting from the header: they copy its width.
  let headWidth = $state(0);
  let scrollTop = $state(0);
  let viewport = $state(500);
  const first = $derived(Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN));
  const visible = $derived(rows.slice(first, first + Math.ceil(viewport / ROW_HEIGHT) + OVERSCAN * 2));
  const selectedRow = $derived(session.selected === null ? null : rows[session.selected]);

  $effect(() => {
    void run.rows;
    if (scroller && run.phase === 'starting') scroller.scrollTop = 0;
  });

  const colLayout = $derived(columnLayout(rows, columns));
  const template = $derived(gridTemplate(colLayout));

  function openMenu(e: MouseEvent, row: DisplayRow, col: string) {
    e.stopPropagation();
    const value = cellValue(row, col);
    if (col === TIMESTAMP || col === SOURCE) {
      session.selected = row.index;
      return;
    }
    session.menu = { x: e.clientX, y: e.clientY, path: col, value, source: row.source || undefined, row: entries ? undefined : row.raw };
  }

  function exportAs(kind: 'csv' | 'json') {
    const stamp = new Date().toISOString().slice(0, 19).replaceAll(':', '-');
    if (kind === 'csv') download(`plumb-${stamp}.csv`, toCSV(rows, columns), 'text/csv');
    else download(`plumb-${stamp}.json`, toJSON(rows), 'application/json');
  }

  async function copyQuery() {
    try {
      await navigator.clipboard.writeText(run.query ?? '');
      session.notify('Generated query copied');
    } catch {
      session.notify('Could not access the clipboard', 'error');
    }
  }
</script>

<section class="results">
  <div class="status" data-testid="status">
    {#if run.phase === 'starting'}<span class="muted">Starting query…</span>{/if}
    {#if run.phase === 'running'}<span class="spin">◌</span><span>{run.status ?? 'Running'}… {formatCount(rows.length)} rows so far</span>{/if}
    {#if run.phase === 'done'}
      <span><strong>{formatCount(rows.length)}</strong> rows</span>
      {#if rows.length >= limit && entries}<span class="warn">row limit reached: narrow the query or raise the limit</span>{/if}
      {#if elapsed}<span class="muted">{elapsed}s</span>{/if}
    {/if}
    {#if run.stats}
      <span class="muted" title="Billed by Logs Insights">scanned <strong>{formatBytes(run.stats.bytesScanned)}</strong></span>
      <span class="muted">{formatCount(run.stats.recordsMatched)} matched / {formatCount(run.stats.recordsScanned)} scanned records</span>
    {/if}
    <span class="spacer"></span>
    <button class="ghost" disabled={!rows.length} onclick={() => exportAs('csv')}>Export CSV</button>
    <button class="ghost" disabled={!rows.length} onclick={() => exportAs('json')}>Export JSON</button>
    <button class="ghost" disabled={!run.query} onclick={copyQuery}>Copy query</button>
  </div>

  {#if run.error}
    <div class={run.phase === 'cancelled' ? 'warn-box' : 'err-box'} data-testid="run-error">
      {#if run.errorCode === 'credentials'}<strong>AWS sign-in: </strong>{/if}{run.error}
      {#if run.errorCode === 'credentials' && session.boot?.canSignIn}<SignIn />{/if}
    </div>
  {/if}

  {#if series && series.series.length}
    <div class="ts" data-testid="series">
      <div class="ts-head">
        <CollapseButton panel="series" name="time series chart" />
        <span class="muted">Time series</span>
      </div>
      {#if !layout.collapsed('series')}
        <Chart xs={series.xs} series={series.series} height={layout.size('series') ?? 160} onselect={(s, e) => session.zoomTo(s, e)} />
      {/if}
    </div>
    {#if !layout.collapsed('series')}
      <Splitter panel="series" axis="y" label="Resize time series chart" measure={() => 160} />
    {/if}
  {/if}

  {#if rows.length}
    <div class="table-wrap">
      <div
        class="table"
        bind:this={scroller}
        bind:clientHeight={viewport}
        onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
        data-testid="results-table"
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
              class:selected={session.selected === row.index}
              style:grid-template-columns={template}
              style:top="{row.index * ROW_HEIGHT}px"
              style:width={headWidth ? `${headWidth}px` : undefined}
              onclick={() => (session.selected = row.index)}
              onkeydown={(e) => e.key === 'Enter' && (session.selected = row.index)}
              role="row"
              tabindex="0"
            >
              {#each columns as col, c (col)}
                {@const v = cellValue(row, col)}
                <div class="cell" class:mono={col !== SOURCE} class:num={colLayout[c]?.numeric} title={v}>
                  {#if col === SOURCE}
                    <span class="src src-{row.source || 'other'}">{row.source || '—'}</span>
                  {:else}
                    <button class="val" onclick={(e) => openMenu(e, row, col)}><span>{v}</span></button>
                  {/if}
                </div>
              {/each}
            </div>
          {/each}
        </div>
      </div>
      {#if selectedRow}
        <Splitter panel="detail" axis="x" invert label="Resize entry detail" measure={() => detailEl?.offsetWidth ?? 480} />
        <aside class="detail" data-testid="detail" bind:this={detailEl} style:width="{layout.size('detail') ?? 480}px">
          <div class="detail-head">
            <strong>Entry #{selectedRow.index + 1}</strong>
            {#if selectedRow.source}<span class="src src-{selectedRow.source}">{selectedRow.source}</span>{/if}
            <span class="spacer"></span>
            <button
              class="ghost"
              onclick={() => navigator.clipboard.writeText(JSON.stringify(selectedRow.entry ?? selectedRow.raw, null, 2)).then(() => session.notify('Entry copied as JSON'))}
              >Copy JSON</button
            >
            <button class="ghost" aria-label="Close" onclick={() => (session.selected = null)}>✕</button>
          </div>
          {#if !entries}
            <button class="primary drill" onclick={() => session.showEntries(selectedRow.raw)}>Show entries for this row →</button>
          {/if}
          <JsonTree value={selectedRow.entry ?? selectedRow.raw} source={selectedRow.source} row={entries ? undefined : selectedRow.raw} />
        </aside>
      {/if}
    </div>
  {:else if run.phase === 'done'}
    <div class="empty muted">No results for this step. Widen the time range or remove a filter.</div>
  {/if}
</section>

<style>
  .results { display: flex; flex-direction: column; gap: 8px; flex: 1; min-height: 220px; }
  .status { display: flex; gap: 12px; align-items: center; font-size: 12px; flex-wrap: wrap; }
  .spacer { flex: 1; }
  .warn { color: var(--warn); font-weight: 600; }
  .spin { display: inline-block; animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .ts-head { display: flex; align-items: center; gap: 6px; font-size: 12px; }
  .ts { flex-shrink: 0; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); padding: 6px; }
  .table-wrap { display: flex; gap: 8px; flex: 1; min-height: 160px; }
  .table { flex: 1; overflow: auto; position: relative; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); }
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
  .detail {
    flex-shrink: 0; max-width: 75%; overflow: auto; background: var(--panel); border: 1px solid var(--border);
    border-radius: var(--radius); padding: 8px 10px;
  }
  .detail-head { display: flex; gap: 8px; align-items: center; position: sticky; top: -8px; background: var(--panel); padding: 4px 0; }
  .drill { margin: 6px 0; }
  .empty { padding: 24px; text-align: center; }
</style>
