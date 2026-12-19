<script lang="ts">
  // Compare (D54): picks the current step's Baseline and shows how its run is
  // going, with the bytes it scanned, next to the step's own.
  import { session } from '../lib/session.svelte';
  import { COMPARE_PRESETS, type Compare } from '../lib/compare';
  import { formatBytes } from '../lib/results';
  import { fromLocalInput, resolve, toLocalInput } from '../lib/time';
  import { stepRange } from '../lib/trail';

  const OFF = '';
  const CUSTOM = 'range';
  const ENV_PREFIX = 'env:';

  const step = $derived(session.step!);
  const compare = $derived(step.compare);
  const baseline = $derived(session.baseline);
  const otherEnvs = $derived((session.boot?.catalog?.environments ?? []).filter((e) => e.name !== session.trail?.ctx.env));

  function choiceOf(c: Compare | undefined): string {
    if (!c) return OFF;
    if (c.kind === 'env') return ENV_PREFIX + c.env;
    if (c.kind === 'range') return CUSTOM;
    return COMPARE_PRESETS.find((p) => JSON.stringify(p.compare) === JSON.stringify(c))?.id ?? OFF;
  }

  let editingRange = $state(false);
  let from = $state('');
  let to = $state('');
  const choice = $derived(editingRange ? CUSTOM : choiceOf(compare));

  function pick(value: string) {
    editingRange = false;
    if (value === OFF) return session.setCompare(undefined);
    if (value.startsWith(ENV_PREFIX)) return session.setCompare({ kind: 'env', env: value.slice(ENV_PREFIX.length) });
    if (value === CUSTOM) {
      // Start from the range just before the current one, of the same length.
      const cur = session.run.range ?? resolve(stepRange(session.trail!));
      const r = compare?.kind === 'range' ? compare : { start: 2 * cur.start - cur.end, end: cur.start };
      from = toLocalInput(r.start);
      to = toLocalInput(r.end);
      editingRange = true;
      return;
    }
    const preset = COMPARE_PRESETS.find((p) => p.id === value);
    if (preset) session.setCompare(preset.compare);
  }

  function applyRange() {
    const start = fromLocalInput(from);
    const end = fromLocalInput(to);
    if (Number.isNaN(start) || Number.isNaN(end) || end <= start) {
      session.notify('The end of the Baseline range must be after its start', 'error');
      return;
    }
    editingRange = false;
    session.setCompare({ kind: 'range', start, end });
  }
</script>

<div class="compare" data-testid="compare">
  <label class="muted" for="compare-select">Compare with</label>
  <select
    id="compare-select"
    value={choice}
    onchange={(e) => pick(e.currentTarget.value)}
    data-testid="compare-select"
    title="Run the same query over a Baseline: a second query, billed like this one"
  >
    <option value={OFF}>Off</option>
    {#each COMPARE_PRESETS as p (p.id)}<option value={p.id}>{p.label}</option>{/each}
    <option value={CUSTOM}>Custom range…</option>
    {#each otherEnvs as e (e.name)}<option value={ENV_PREFIX + e.name}>{e.label}{e.danger ? ' ⚠' : ''}</option>{/each}
  </select>
  {#if editingRange}
    <input type="datetime-local" bind:value={from} aria-label="Baseline from" data-testid="compare-from" />
    <input type="datetime-local" bind:value={to} aria-label="Baseline to" data-testid="compare-to" />
    <button class="small" onclick={applyRange} data-testid="compare-apply">Apply</button>
  {/if}
  {#if compare && !editingRange}
    <span class="muted" data-testid="compare-status">
      {#if baseline.phase === 'starting' || baseline.phase === 'running'}
        <span class="spin">◌</span> Baseline ({session.baselineLabel})…
      {:else if baseline.phase === 'done'}
        Baseline: {session.baselineLabel}
      {/if}
      {#if baseline.stats}· scanned <strong title="Billed by Logs Insights">{formatBytes(baseline.stats.bytesScanned)}</strong>{/if}
    </span>
    {#if baseline.error}<span class={baseline.phase === 'cancelled' ? 'warn' : 'err'} data-testid="compare-error">{baseline.error}</span>{/if}
  {/if}
</div>

<style>
  .compare { display: flex; align-items: center; gap: 6px; font-size: 12px; flex-wrap: wrap; }
  select, input { font-size: 12px; padding: 2px 4px; }
  .small { padding: 1px 8px; font-size: 12px; }
  .err { color: var(--danger); }
  .warn { color: var(--warn); }
  .spin { display: inline-block; animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
</style>
