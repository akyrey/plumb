<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { parseBin, parseInsightsTime } from '../lib/time';
  import { formatCount } from '../lib/results';
  import Chart from './Chart.svelte';
  import CollapseButton from './CollapseButton.svelte';
  import { layout } from '../lib/layout.svelte';

  const height = $derived(layout.size('histogram') ?? 110);

  const h = $derived(session.histogram);
  const data = $derived.by(() => {
    const bin = h.bin ?? '';
    const col = `bin(${bin})`;
    const binMs = parseBin(bin);
    const points = h.rows
      .map((r) => ({ t: parseInsightsTime(r[col] ?? ''), n: Number(r.count ?? 0) }))
      .filter((p) => !Number.isNaN(p.t))
      .sort((a, b) => a.t - b.t);
    // Fill empty buckets with zero so gaps are visible.
    const range = session.run.range;
    const xs: number[] = [];
    const ys: number[] = [];
    if (range && binMs > 0 && (range.end - range.start) / binMs <= 2000) {
      const byT = new Map(points.map((p) => [p.t, p.n]));
      for (let t = Math.floor(range.start / binMs) * binMs; t <= range.end; t += binMs) {
        xs.push(t / 1000);
        ys.push(byT.get(t) ?? 0);
      }
    } else {
      for (const p of points) {
        xs.push(p.t / 1000);
        ys.push(p.n);
      }
    }
    return { xs, ys, total: points.reduce((a, p) => a + p.n, 0) };
  });
</script>

<section class="histogram" data-testid="histogram">
  <div class="head">
    <CollapseButton panel="histogram" name="histogram" />
    <span class="muted">Matching entries over time</span>
    {#if h.phase === 'running'}<span class="muted">counting…</span>{/if}
    {#if h.phase === 'done'}<span>{formatCount(data.total)} entries · {h.bin} bins</span>{/if}
    {#if h.phase === 'error'}<span class="err">{h.error}</span>{/if}
    <span class="spacer"></span>
    {#if !layout.collapsed('histogram')}<span class="muted hint">drag across the chart to zoom the time range</span>{/if}
  </div>
  {#if layout.collapsed('histogram')}
    <!-- collapsed: header only -->
  {:else if data.xs.length}
    <Chart xs={data.xs} series={[{ label: 'entries', values: data.ys }]} bars {height} onselect={(s, e) => session.zoomTo(s, e)} />
  {:else}
    <div class="empty muted" style:height="{height}px">{h.phase === 'running' || session.run.phase === 'running' ? '…' : session.run.held ? 'Not run yet' : 'No data'}</div>
  {/if}
</section>

<style>
  .histogram { flex-shrink: 0; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); padding: 6px 10px; }
  .head { display: flex; gap: 10px; align-items: center; font-size: 12px; }
  .spacer { flex: 1; }
  .hint { font-size: 11px; }
  .err { color: var(--danger); }
  .empty { display: grid; place-items: center; }
</style>
