<script lang="ts">
  // The Endpoint health board (docs/adr/0006): one row per Endpoint, sortable,
  // rows over the team's thresholds flagged, each opening a Trail in a new tab.
  import { session } from '../lib/session.svelte';
  import { breaches, formatBoardSort, parseBoardSort, sortEndpoints, sparkPath, toEndpointRows, trendSeries, type BoardMetric, type EndpointRow } from '../lib/board';
  import type { BoardSortKey } from '../lib/trail';
  import type { BoardConfig } from '../lib/types';
  import { formatBytes, formatCount } from '../lib/results';
  import { sourceLabel } from '../lib/sourceLabel';
  import { parseBin } from '../lib/time';

  const { board }: { board: BoardConfig } = $props();

  const SPARK_W = 96;
  const SPARK_H = 20;

  const run = $derived(session.run);
  const trend = $derived(session.histogram);
  const step = $derived(session.step!);
  const sort = $derived(parseBoardSort(step.boardSort));
  const rows = $derived(sortEndpoints(toEndpointRows(run.rows, board), sort));
  const flagged = $derived(new Map(rows.map((r) => [r.endpoint, new Set<BoardMetric>(breaches(r, board))])));
  const series = $derived(
    trend.phase === 'done' && trend.bin && run.range ? trendSeries(trend.rows, board, parseBin(trend.bin), run.range) : new Map(),
  );
  const scanned = $derived((run.stats?.bytesScanned ?? 0) + (trend.stats?.bytesScanned ?? 0));
  const busy = $derived(run.phase === 'starting' || run.phase === 'running');
  const failingQuery = $derived(session.savedQuery(board.failing));

  const columns: { key: BoardSortKey; label: string; title: string; numeric: boolean }[] = [
    { key: 'endpoint', label: 'Endpoint', title: 'HTTP method and route name', numeric: false },
    { key: 'requests', label: 'Requests', title: 'Requests in the time range', numeric: true },
    { key: 'serverErrorPct', label: '5xx', title: 'Share of Requests answered with a 5xx status', numeric: true },
    { key: 'clientErrorPct', label: '4xx', title: 'Share of Requests answered with a 4xx status', numeric: true },
    { key: 'p50', label: 'p50', title: 'Median latency', numeric: true },
    { key: 'p95', label: 'p95', title: '95th percentile latency', numeric: true },
    { key: 'p99', label: 'p99', title: '99th percentile latency', numeric: true },
  ];

  function sortBy(key: BoardSortKey) {
    const desc = sort.key === key ? !sort.desc : key !== 'endpoint';
    session.setView({ boardSort: formatBoardSort({ key, desc }) });
  }

  function ariaSort(key: BoardSortKey): 'ascending' | 'descending' | 'none' {
    if (sort.key !== key) return 'none';
    return sort.desc ? 'descending' : 'ascending';
  }

  function pct(v: number): string {
    return v === 0 ? '0%' : v < 0.1 ? '<0.1%' : `${v.toFixed(1)}%`;
  }

  function ms(v: number | null): string {
    if (v === null) return '–';
    return v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`;
  }

  function limitOf(key: BoardMetric): string {
    const t = board.thresholds;
    const v = { serverErrorPct: t.serverErrorPercent, clientErrorPct: t.clientErrorPercent, p50: t.p50Ms, p95: t.p95Ms, p99: t.p99Ms }[key];
    if (!v) return '';
    return key.endsWith('Pct') ? `over ${v}%` : `over ${ms(v)}`;
  }

  function cell(r: EndpointRow, key: BoardMetric): string {
    return key === 'serverErrorPct' || key === 'clientErrorPct' ? pct(r[key]) : ms(r[key]);
  }

  const metrics: BoardMetric[] = ['serverErrorPct', 'clientErrorPct', 'p50', 'p95', 'p99'];
</script>

<section class="board" data-testid="board">
  <div class="head">
    <h2>{board.name}</h2>
    <span class="muted">per Endpoint, from {sourceLabel(session.cfg.sources, board.source)}</span>
    {#if busy}<span class="muted"><span class="spin">◌</span> Running…</span>{/if}
    {#if run.phase === 'done'}
      <span class="muted" title="Billed by Logs Insights: the board's query{board.trend ? ' and its sparkline query' : ''}"
        >scanned <strong>{formatBytes(scanned)}</strong></span
      >
    {/if}
    <span class="spacer"></span>
    <button class={run.held ? 'primary' : ''} onclick={() => session.refresh()} disabled={busy} data-testid="board-run">{run.held ? 'Run board' : '⟳ Refresh'}</button>
    <button class="ghost" onclick={() => session.blankQuery()} title="Replace the board with an empty query in this tab">Write a query instead</button>
  </div>

  {#if run.held}
    <div class="warn-box" data-testid="board-held">
      Not run on its own: this is {session.environment?.label ?? 'a production Environment'} over more than the default range, which may scan a lot of
      data. Narrow the time range, or <strong>Run board</strong>.
    </div>
  {/if}
  {#if run.error}
    <div class={run.phase === 'cancelled' ? 'warn-box' : 'err-box'}>{run.error}</div>
  {/if}

  {#if rows.length}
    <div class="table-wrap">
      <table data-testid="board-table">
        <thead>
          <tr>
            {#each columns as c (c.key)}
              <th class:num={c.numeric} aria-sort={ariaSort(c.key)}>
                <button class="sort" title="{c.title}. Click to sort." onclick={() => sortBy(c.key)}
                  >{c.label}{#if sort.key === c.key}<span aria-hidden="true">{sort.desc ? ' ▾' : ' ▴'}</span>{/if}</button
                >
              </th>
              {#if c.key === 'requests' && board.trend}<th class="spark-col" title="Requests (line) and 5xx (red) over the range">Trend</th>{/if}
            {/each}
            <th><span class="visually-hidden">Open</span></th>
          </tr>
        </thead>
        <tbody>
          {#each rows as r (r.endpoint)}
            {@const over = flagged.get(r.endpoint) ?? new Set()}
            {@const t = series.get(r.endpoint)}
            <tr class:flagged={over.size > 0} data-testid="board-row">
              <td class="endpoint mono">
                <button class="link" data-testid="board-endpoint" title="Open this Endpoint's entries in a new tab" onclick={() => session.openEndpointEntries(r)}>{r.endpoint}</button>
              </td>
              <td class="num">{formatCount(r.requests)}</td>
              {#if board.trend}
                <td class="spark-col">
                  {#if t}
                    <svg width={SPARK_W} height={SPARK_H} viewBox="0 0 {SPARK_W} {SPARK_H}" aria-hidden="true">
                      <path d={sparkPath(t.requests, SPARK_W, SPARK_H)} class="line" />
                      {#if t.serverErrors.some((v: number) => v > 0)}<path d={sparkPath(t.serverErrors, SPARK_W, SPARK_H)} class="errs" />{/if}
                    </svg>
                  {/if}
                </td>
              {/if}
              {#each metrics as m (m)}
                <td class="num" class:over={over.has(m)} title={over.has(m) ? limitOf(m) : ''} data-testid="board-{m}">{cell(r, m)}</td>
              {/each}
              <td class="actions">
                {#if failingQuery && r.serverErrors > 0}
                  <button class="ghost" title="Collect this Endpoint's 5xx Requests and open {failingQuery.name} on them, in a new tab" onclick={() => session.openFailingRequests(r)} data-testid="board-failing"
                    >{formatCount(r.serverErrors)} failing →</button
                  >
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if run.phase === 'done'}
    <div class="empty muted">No Requests in {sourceLabel(session.cfg.sources, board.source)} for this range and these Apps.</div>
  {/if}
</section>

<style>
  .board { display: flex; flex-direction: column; gap: 8px; flex: 1; min-height: 0; }
  .head { display: flex; align-items: baseline; gap: 12px; flex-wrap: wrap; font-size: 12px; }
  h2 { margin: 0; font-size: 15px; }
  .spacer { flex: 1; }
  .spin { display: inline-block; animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .table-wrap { overflow: auto; border: 1px solid var(--border); border-radius: var(--radius); background: var(--panel); }
  table { border-collapse: collapse; width: 100%; font-size: 12px; }
  th, td { padding: 4px 10px; border-bottom: 1px solid var(--border); text-align: left; white-space: nowrap; }
  thead th { position: sticky; top: 0; background: var(--panel-2); }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  th.num .sort { text-align: right; width: 100%; }
  .sort { border: none; background: transparent; padding: 0; font-weight: 600; color: var(--text); }
  tr.flagged td:first-child { box-shadow: inset 3px 0 0 var(--danger); }
  td.over { color: var(--danger); font-weight: 600; background: var(--danger-soft); }
  .link { border: none; background: transparent; padding: 0; color: var(--accent); font-family: var(--mono); text-align: left; }
  .link:hover { text-decoration: underline; }
  .spark-col { width: 100px; }
  .line { fill: none; stroke: var(--accent); stroke-width: 1.2; }
  .errs { fill: none; stroke: var(--danger); stroke-width: 1.2; }
  .actions { text-align: right; }
  .actions button { font-size: 12px; padding: 1px 6px; }
  .empty { padding: 24px; text-align: center; }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
