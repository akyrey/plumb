<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { aggregateColumns, nearestIndex, entryColumns, formatBytes, formatCount, isEntries, prepare, toCSV, toJSON } from '../lib/results';
  import { groupByColumns, hasStats, isBinColumn } from '../lib/insightsText';
  import { parseBin, parseInsightsTime } from '../lib/time';
  import Chart from './Chart.svelte';
  import DataTable from './DataTable.svelte';
  import EntryDetail from './EntryDetail.svelte';
  import FacetsPanel from './FacetsPanel.svelte';
  import { showsFacets, withStepSource } from '../lib/facets';
  import CollapseButton from './CollapseButton.svelte';
  import SignIn from './SignIn.svelte';
  import Splitter from './Splitter.svelte';
  import TimelinePanel from './TimelinePanel.svelte';
  import PatternTable from './PatternTable.svelte';
  import { defaultPatternField, isPatternResult, patternFieldOptions } from '../lib/patterns';
  import JobsPanel from './JobsPanel.svelte';
  import { layout } from '../lib/layout.svelte';
  import { timelineEligible } from '../lib/trail';
  import CompareBar from './CompareBar.svelte';
  import { saveFile } from '../lib/shell';
  import CompareTable from './CompareTable.svelte';
  import { canCompare, offsetMs } from '../lib/compare';
  import { compareTable, overlaySeries } from '../lib/compareJoin';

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

  // Compare (D54): the Baseline joined with the result, or overlaid on its chart.
  const comparable = $derived(canCompare(step));
  const baseline = $derived(session.baseline);
  const compared = $derived(!!step.compare && comparable && run.phase === 'done' && baseline.phase === 'done');
  const joined = $derived(compared ? compareTable(step, run.rows, baseline.rows, run.fields) : null);
  const chart = $derived(
    series && binCol && compared && run.range
      ? overlaySeries(series, baseline.rows, binCol, offsetMs(step.compare!, run.range), parseBin(binCol.slice('bin('.length, -1)))
      : series,
  );

  const canTimeline = $derived(timelineEligible(step, session.cfg));
  // Gated on canTimeline too, so a step that lost its request filter falls back to the table it can switch to.
  const showTimeline = $derived(canTimeline && step.view === 'timeline' && entries && rows.length > 0);

  // A step opened around an entry selects the row nearest to it, once per run.
  let anchoredRun = '';
  $effect(() => {
    if (run.phase !== 'done' || step.anchor === undefined) return;
    const key = `${step.id}:${run.startedAt}`;
    if (key === anchoredRun) return;
    anchoredRun = key;
    session.selected = nearestIndex(rows, step.anchor);
  });

  // Message Patterns (D46): group raw entries by pattern; a pattern step shows its own table.
  const showPatterns = $derived(!!step.pattern && isPatternResult(run.rows));
  // Any step listing raw entries (no stats or pattern), even one whose fields leave out @message.
  const canGroupByPattern = $derived(step.mode !== 'jobs' && !step.pattern && !hasStats(step.text) && step.view !== 'timeline' && rows.length > 0);
  const patternFields = $derived(patternFieldOptions(session.cfg, step.sources));
  // Defaults per step; the picker overrides it until the step changes.
  let patternField = $derived(defaultPatternField(session.cfg, step.sources));

  const selectedRow = $derived(session.selected === null ? null : rows[session.selected]);
  // Facets count only the loaded rows: say so when the row limit cut the result.
  const matched = $derived(Math.max(rows.length, run.stats?.recordsMatched ?? 0));
  // Entries, and the columns of a query ending in `fields` (D53); never stats or pattern rows.
  const facetsShown = $derived(showsFacets(run.rows, step.text));
  const facetRows = $derived(withStepSource(rows, step.sources));
  const facetNote = $derived(rows.length >= limit ? `Counts cover the ${formatCount(rows.length)} loaded rows, not all ${formatCount(matched)} matches.` : '');

  async function exportAs(kind: 'csv' | 'json') {
    const stamp = new Date().toISOString().slice(0, 19).replaceAll(':', '-');
    try {
      const saved = kind === 'csv'
        ? await saveFile(`plumb-${stamp}.csv`, toCSV(rows, columns), 'text/csv')
        : await saveFile(`plumb-${stamp}.json`, toJSON(rows), 'application/json');
      if (saved) session.notify(`Exported ${formatCount(rows.length)} rows as ${kind.toUpperCase()}`);
    } catch (err) {
      session.notify(err instanceof Error ? err.message : 'Could not export the rows', 'error');
    }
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
    {#if run.held}<span class="muted">Not run yet</span>{/if}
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
    {#if comparable}<CompareBar />{/if}
    {#if canTimeline}
      <div class="seg" role="group" aria-label="Show results as">
        <button class:active={step.view !== 'timeline'} aria-pressed={step.view !== 'timeline'} onclick={() => session.setView({ view: 'table' })} data-testid="view-table">Table</button>
        <button class:active={step.view === 'timeline'} aria-pressed={step.view === 'timeline'} onclick={() => session.setView({ view: 'timeline' })} data-testid="view-timeline">Timeline</button>
      </div>
    {/if}
    {#if canGroupByPattern}
      <div class="seg" role="group" aria-label="Group by message pattern">
        <button onclick={() => session.groupByPattern(patternField)} data-testid="group-by-pattern" title="Cluster similar entries into templates (Insights pattern command)">Group by pattern</button>
        {#if patternFields.length > 1}
          <select bind:value={patternField} aria-label="Field to group by pattern" data-testid="pattern-field">
            {#each patternFields as f (f)}<option value={f}>{f}</option>{/each}
          </select>
        {/if}
      </div>
    {/if}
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

  {#if run.held}
    <div class="empty muted" data-testid="not-run">This query has not run yet: check it, its Environment and time range, then press <strong>Run</strong>.</div>
  {/if}

  {#if series && series.series.length}
    <div class="ts" data-testid="series">
      <div class="ts-head">
        <CollapseButton panel="series" name="time series chart" />
        <span class="muted">Time series</span>
      </div>
      {#if !layout.collapsed('series')}
        <Chart xs={chart!.xs} series={chart!.series} height={layout.size('series') ?? 160} onselect={(s, e) => session.zoomTo(s, e)} />
      {/if}
    </div>
    {#if !layout.collapsed('series')}
      <Splitter panel="series" axis="y" label="Resize time series chart" measure={() => 160} />
    {/if}
  {/if}

  {#if showTimeline}
    <TimelinePanel {rows} {step} {limit} />
  {/if}

  {#if step.mode === 'jobs'}
    {#if run.phase === 'done' || rows.length}
      <JobsPanel rows={run.rows} {step} {limit} windowEnd={Math.min(Date.now(), run.range?.end ?? Date.now())} />
    {/if}
  {:else if joined}
    <CompareTable table={joined} baselineLabel={session.baselineLabel} pattern={!!step.pattern} onentries={(r) => session.showEntries(r)} />
  {:else if showPatterns}
    <PatternTable rows={run.rows} field={step.pattern!} onentries={(tpl) => session.showPatternEntries(tpl)} />
  {:else if rows.length}
    <div class="table-wrap">
      {#if facetsShown}<FacetsPanel rows={facetRows} note={facetNote} />{/if}
      <DataTable
        {rows}
        {columns}
        {entries}
        {groupCols}
        selected={session.selected}
        onselect={(i) => (session.selected = i)}
        resetKey={`${step.id}:${run.startedAt}`}
      />
      {#if selectedRow}
        <EntryDetail
          row={selectedRow}
          {entries}
          title="Entry #{selectedRow.index + 1}"
          onclose={() => (session.selected = null)}
          onshowentries={(r) => session.showEntries(r.raw)}
          onaround={(at) => session.openAround(at)}
        />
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
  .empty { padding: 24px; text-align: center; }
  .seg { display: flex; }
  .seg button { border-radius: 0; margin-left: -1px; padding: 2px 8px; font-size: 12px; }
  .seg button:first-child { border-radius: var(--radius) 0 0 var(--radius); }
  .seg button:last-child { border-radius: 0 var(--radius) var(--radius) 0; }
  .seg select { border-radius: 0 var(--radius) var(--radius) 0; margin-left: -1px; padding: 2px 4px; font-size: 12px; }
  .seg button:has(+ select) { border-radius: var(--radius) 0 0 var(--radius); }
  .seg button.active { background: var(--accent-soft); border-color: var(--accent); position: relative; }
</style>
