<script lang="ts">
  // Message Patterns of a pattern step (D45): most frequent first, with a
  // ratio bar, the severity Insights inferred, and tokens highlighted.
  import { patternRows, patternSegments } from '../lib/patterns';
  import { formatCount } from '../lib/results';
  import type { Row } from '../lib/types';

  interface Props {
    rows: Row[];
    /** The field the step groups by, shown in the header. */
    field: string;
    onentries: (template: string) => void;
  }
  let { rows, field, onentries }: Props = $props();

  const patterns = $derived(patternRows(rows));
  const PERCENT = 100;

  function severityClass(label: string | undefined): string {
    const l = (label ?? '').toLowerCase();
    if (l.startsWith('err') || l.startsWith('crit') || l.startsWith('fatal')) return 'sev-error';
    if (l.startsWith('warn')) return 'sev-warn';
    return 'sev-info';
  }

  function percent(ratio: number | undefined): string {
    return ratio === undefined ? '' : `${(ratio * PERCENT).toFixed(ratio < 0.01 ? 2 : 1)}%`;
  }
</script>

<div class="patterns" data-testid="pattern-table">
  <div class="row head">
    <div>Count</div>
    <div>Share</div>
    <div>Severity</div>
    <div>Pattern of <span class="mono">{field}</span></div>
    <div></div>
  </div>
  {#each patterns as p (p.index)}
    <div class="row" data-testid="pattern-row">
      <div class="num mono">{formatCount(p.count)}</div>
      <div class="share" title={percent(p.ratio)}>
        {#if p.ratio !== undefined}
          <span class="bar"><span style:width="{Math.min(1, Math.max(0, p.ratio)) * PERCENT}%"></span></span>
          <span class="muted num">{percent(p.ratio)}</span>
        {/if}
      </div>
      <div>{#if p.severity}<span class="sev {severityClass(p.severity)}">{p.severity}</span>{/if}</div>
      <div class="pattern mono" title={p.pattern}>
        {#each patternSegments(p.pattern) as seg, i (i)}
          {#if seg.token}<mark class="token">{seg.text}</mark>{:else}{seg.text}{/if}
        {/each}
      </div>
      <div>
        <button class="ghost small" data-testid="pattern-entries" onclick={() => onentries(p.pattern)}>Show entries</button>
      </div>
    </div>
  {/each}
</div>

<style>
  .patterns { flex: 1; min-height: 0; overflow: auto; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); }
  .row {
    display: grid; grid-template-columns: 80px 150px 80px minmax(0, 1fr) auto; gap: 8px; align-items: center;
    padding: 4px 8px; border-bottom: 1px solid var(--border); min-height: 26px;
  }
  .row:not(.head):hover { background: var(--panel-2); }
  .head { position: sticky; top: 0; z-index: 1; background: var(--panel-2); font-weight: 600; font-size: 12px; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .share { display: flex; align-items: center; gap: 6px; font-size: 12px; }
  .bar { flex: 1; height: 8px; background: var(--panel-2); border: 1px solid var(--border); border-radius: 4px; overflow: hidden; }
  .bar span { display: block; height: 100%; background: var(--accent); }
  .sev { font-size: 11px; padding: 1px 6px; border-radius: 999px; border: 1px solid currentColor; }
  .sev-error { color: var(--danger); }
  .sev-warn { color: var(--warn); }
  .sev-info { color: var(--muted); }
  .pattern { white-space: pre-wrap; word-break: break-all; }
  .token { background: var(--accent-soft); color: var(--accent); border-radius: 3px; padding: 0 2px; font-weight: 600; }
  .small { padding: 1px 8px; font-size: 12px; }
</style>
