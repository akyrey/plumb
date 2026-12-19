<script lang="ts">
  // Compare (D54): a grouped or pattern step joined with its Baseline. Each
  // numeric column shows now, the Baseline, and the absolute and % change;
  // rows only in one result are marked new or gone. Biggest change first;
  // every header sorts.
  import {
    defaultSort,
    formatDelta,
    formatMetric,
    formatPct,
    sortCompare,
    type CompareRow,
    type CompareSort,
    type CompareSortBy,
    type CompareTable,
  } from '../lib/compareJoin';
  import { patternSegments } from '../lib/patterns';
  import { formatCount } from '../lib/results';
  import type { Row } from '../lib/types';

  interface Props {
    table: CompareTable;
    /** Words for the Baseline, for headers and titles. */
    baselineLabel: string;
    /** A pattern step highlights tokens in its key column. */
    pattern?: boolean;
    onentries: (row: Row) => void;
  }
  let { table, baselineLabel, pattern = false, onentries }: Props = $props();

  /** Rendered rows at most: the rest are counted, not drawn. */
  const MAX_ROWS = 1000;
  const FIGURES: { by: CompareSortBy; label: string; title: string }[] = [
    { by: 'current', label: 'now', title: 'In the current range' },
    { by: 'baseline', label: 'baseline', title: 'In the Baseline' },
    { by: 'delta', label: 'Δ', title: 'Change: now − baseline' },
    { by: 'pct', label: 'Δ%', title: 'Change in % of the baseline' },
  ];

  let chosen = $state<CompareSort | null>(null);
  const sort = $derived(chosen ?? defaultSort(table));
  const sorted = $derived(sortCompare(table.rows, sort));
  const shown = $derived(sorted.slice(0, MAX_ROWS));
  const counts = $derived({
    new: table.rows.filter((r) => r.status === 'new').length,
    gone: table.rows.filter((r) => r.status === 'gone').length,
  });
  const template = $derived(
    ['70px', ...table.keyCols.map(() => 'minmax(120px, 2fr)'), ...table.metricCols.flatMap(() => ['repeat(4, minmax(64px, 1fr))']), ...table.infoCols.map(() => 'minmax(80px, 1fr)'), 'auto'].join(' '),
  );

  function sortBy(col: string, by: CompareSortBy) {
    const same = sort.col === col && sort.by === by;
    chosen = { col, by, desc: same ? !sort.desc : by !== 'key' };
  }

  function arrow(col: string, by: CompareSortBy): string {
    if (sort.by === 'absDelta' && by === 'delta' && sort.col === col) return ' ↕';
    return sort.col === col && sort.by === by ? (sort.desc ? ' ↓' : ' ↑') : '';
  }

  function trend(r: CompareRow, col: string): string {
    const d = r.metrics[col]?.delta;
    return d === null || d === undefined || d === 0 ? '' : d > 0 ? 'up' : 'down';
  }
</script>

<div class="compare-table" data-testid="compare-table">
  <div class="summary muted">
    Compared with <strong>{baselineLabel}</strong>:
    <span class="new">{formatCount(counts.new)} new</span>,
    <span class="gone">{formatCount(counts.gone)} gone</span>,
    {formatCount(table.rows.length - counts.new - counts.gone)} in both
    {#if sorted.length > MAX_ROWS}· showing the first {formatCount(MAX_ROWS)}{/if}
  </div>
  <div class="scroll">
    <div class="grid" style:grid-template-columns={template} role="table" aria-label="Result compared with its Baseline">
      <div class="row head" role="row">
        <button class="th" role="columnheader" onclick={() => sortBy('', 'status')}>Status{arrow('', 'status')}</button>
        {#each table.keyCols as k (k)}
          <button class="th" role="columnheader" onclick={() => sortBy(k, 'key')}>{k}{arrow(k, 'key')}</button>
        {/each}
        {#each table.metricCols as m (m)}
          {#each FIGURES as f (f.by)}
            <button class="th num" role="columnheader" title="{m}: {f.title}" onclick={() => sortBy(m, f.by)} data-testid="compare-sort-{f.by}">
              {#if f.by === 'current'}<span class="metric">{m}</span>{/if}{f.label}{arrow(m, f.by)}
            </button>
          {/each}
        {/each}
        {#each table.infoCols as c (c)}<div class="th" role="columnheader">{c}</div>{/each}
        <div class="th" role="columnheader"></div>
      </div>
      {#each shown as r (r.id)}
        <div class="row" role="row" data-testid="compare-row" data-status={r.status}>
          <div role="cell"><span class="badge {r.status}">{r.status === 'both' ? '' : r.status}</span></div>
          {#each table.keyCols as k (k)}
            <div role="cell" class="key mono" title={r.keys[k]}>
              {#if pattern}
                {#each patternSegments(r.keys[k]) as seg, i (i)}{#if seg.token}<mark class="token">{seg.text}</mark>{:else}{seg.text}{/if}{/each}
              {:else}{r.keys[k] || '(empty)'}{/if}
            </div>
          {/each}
          {#each table.metricCols as m (m)}
            {@const cell = r.metrics[m]}
            <div role="cell" class="num">{formatMetric(cell.current)}</div>
            <div role="cell" class="num muted">{formatMetric(cell.baseline)}</div>
            <div role="cell" class="num {trend(r, m)}">{formatDelta(cell.delta)}</div>
            <div role="cell" class="num {trend(r, m)}">{formatPct(cell)}</div>
          {/each}
          {#each table.infoCols as c (c)}<div role="cell" class="key">{r.info[c]}</div>{/each}
          <div role="cell">
            {#if r.status !== 'gone'}
              <button class="ghost small" onclick={() => onentries((r.current ?? r.baseline)!)} data-testid="compare-entries">Show entries</button>
            {/if}
          </div>
        </div>
      {/each}
    </div>
  </div>
</div>

<style>
  .compare-table { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 4px; }
  .summary { font-size: 12px; }
  .summary .new { color: var(--danger); font-weight: 600; }
  .summary .gone { color: var(--ok); font-weight: 600; }
  .scroll { flex: 1; min-height: 0; overflow: auto; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); }
  .grid { display: grid; min-width: max-content; }
  .row { display: contents; }
  .row > * { padding: 3px 8px; border-bottom: 1px solid var(--border); min-height: 24px; display: flex; align-items: center; min-width: 0; }
  .row:not(.head):hover > * { background: var(--panel-2); }
  .head > * { position: sticky; top: 0; z-index: 1; background: var(--panel-2); font-weight: 600; font-size: 12px; }
  .th { border: 0; border-bottom: 1px solid var(--border); border-radius: 0; text-align: left; cursor: pointer; gap: 4px; }
  .th:hover { color: var(--accent); }
  .th:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
  .metric { font-family: var(--mono); color: var(--muted); }
  .num { justify-content: flex-end; font-variant-numeric: tabular-nums; font-family: var(--mono); }
  .key { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; display: block; }
  /* More of a figure is usually worse in logs (errors, latency), so up is red. */
  .up { color: var(--danger); }
  .down { color: var(--ok); }
  .badge { font-size: 11px; padding: 0 6px; border-radius: 999px; }
  .badge.new { color: var(--danger); background: var(--danger-soft); border: 1px solid currentColor; }
  .badge.gone { color: var(--ok); border: 1px solid currentColor; }
  .token { background: var(--accent-soft); color: var(--accent); border-radius: 3px; padding: 0 2px; font-weight: 600; }
  .small { padding: 1px 8px; font-size: 12px; }
</style>
