<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { layout } from '../lib/layout.svelte';
  import { resolve } from '../lib/time';
  import { stepRange, WIDE_WINDOW_MS, type Step } from '../lib/trail';
  import type { DisplayRow } from '../lib/results';
  import { buildTimeline, incompleteRequests, sortRequests, LEVEL_ERROR, LEVEL_INFO, LEVEL_WARNING, type SortKey } from '../lib/timeline';
  import CollapseButton from './CollapseButton.svelte';
  import Splitter from './Splitter.svelte';
  import TimelineCanvas from './TimelineCanvas.svelte';

  interface Props {
    rows: DisplayRow[];
    step: Step;
    limit: number;
  }
  let { rows, step, limit }: Props = $props();

  const SORTS: { key: SortKey; label: string }[] = [
    { key: 'total', label: 'Longest first' },
    { key: 'start', label: 'Start time' },
    { key: 'http', label: 'Slowest HTTP' },
    { key: 'jobs', label: 'Most Jobs' },
    { key: 'errors', label: 'Errors first' },
  ];
  const LEVELS = [
    { value: 0, label: 'All levels' },
    { value: LEVEL_INFO, label: 'Info and up' },
    { value: LEVEL_WARNING, label: 'Warning and up' },
    { value: LEVEL_ERROR, label: 'Errors only' },
  ];
  const DEFAULT_HEIGHT = 260;

  const cfg = $derived(session.cfg);
  /** App name per log group, for Requests that cross Apps. */
  const appOf = $derived.by(() => {
    const groups = new Map<string, string>();
    for (const env of session.boot?.catalog?.environments ?? []) for (const app of env.apps) groups.set(app.logGroup, app.name);
    return (group: string) => groups.get(group) ?? group.split('/').pop() ?? '';
  });
  const windowEnd = $derived(session.trail ? resolve(stepRange(session.trail)).end : undefined);
  const timeline = $derived(buildTimeline(rows, cfg, { appOf, windowEnd }));
  const sortKey = $derived(step.sort ?? 'total');
  const order = $derived(sortRequests(timeline.requests, sortKey).map((r) => r.id));
  const incomplete = $derived(incompleteRequests(timeline, rows.length, limit));
  const stacked = $derived(timeline.requests.length > 1);
  const align = $derived(step.align ?? 'aligned');
  const minLevel = $derived(step.minLevel ?? 0);
  const ownWindow = $derived(step.range?.kind === 'absolute' ? step.range : null);
  const canWiden = $derived(!!ownWindow && ownWindow.end - ownWindow.start < WIDE_WINDOW_MS);
  const collapsed = $derived(layout.collapsed('timeline'));
</script>

<div class="panel" data-testid="timeline-panel">
  <div class="head">
    <CollapseButton panel="timeline" name="timeline" />
    <strong>Timeline</strong>
    <span class="muted">
      {#if stacked}{timeline.requests.length} Requests{:else if timeline.requests.length === 1}Request <span class="mono">{timeline.requests[0].id}</span>{:else}no Requests in these rows{/if}
    </span>
    {#if incomplete.size}
      <span class="warn" title="The row limit was reached, so these Requests may be missing entries. Open one to load all of them.">⚠ {incomplete.size} possibly incomplete</span>
    {/if}
    <span class="spacer"></span>
    {#if stacked}
      <select aria-label="Sort Requests" value={sortKey} onchange={(e) => session.setView({ sort: e.currentTarget.value as SortKey })}>
        {#each SORTS as s (s.key)}<option value={s.key}>{s.label}</option>{/each}
      </select>
      <div class="seg" role="group" aria-label="Time axis">
        <button class:active={align === 'aligned'} aria-pressed={align === 'aligned'} onclick={() => session.setView({ align: 'aligned' })} title="Line Requests up on their own start">Aligned</button>
        <button class:active={align === 'absolute'} aria-pressed={align === 'absolute'} onclick={() => session.setView({ align: 'absolute' })} title="Wall-clock time: shows Requests that overlap">Clock</button>
      </div>
    {/if}
    <select aria-label="Minimum level" value={step.minLevel ?? 0} onchange={(e) => session.setView({ minLevel: Number(e.currentTarget.value) || undefined })}>
      {#each LEVELS as l (l.value)}<option value={l.value}>{l.label}</option>{/each}
    </select>
    {#if canWiden}
      <button class="ghost" onclick={() => session.widenStep()} title="Jobs may run after this window: look a whole day ahead" data-testid="timeline-widen">Widen to 24h</button>
    {/if}
  </div>
  {#if !collapsed && timeline.requests.length}
    <TimelineCanvas
      {timeline}
      {order}
      {align}
      {minLevel}
      {incomplete}
      height={layout.size('timeline') ?? DEFAULT_HEIGHT}
      sources={cfg.sources}
      httpSource={cfg.timeline?.request?.source}
      selected={session.selected}
      onselect={(i) => (session.selected = i)}
      onopen={(id, at) => session.openTimeline(id, at)}
    />
  {/if}
</div>
{#if !collapsed && timeline.requests.length}
  <Splitter panel="timeline" axis="y" label="Resize timeline" measure={() => DEFAULT_HEIGHT} />
{/if}

<style>
  .panel { flex-shrink: 0; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); overflow: hidden; }
  .head { display: flex; align-items: center; gap: 8px; padding: 4px 6px; font-size: 12px; flex-wrap: wrap; }
  .spacer { flex: 1; }
  .warn { color: var(--warn); font-weight: 600; }
  select { font-size: 12px; }
  .seg { display: flex; }
  .seg button { border-radius: 0; margin-left: -1px; padding: 3px 8px; font-size: 12px; }
  .seg button:first-child { border-radius: var(--radius) 0 0 var(--radius); }
  .seg button:last-child { border-radius: 0 var(--radius) var(--radius) 0; }
  .seg button.active { background: var(--accent-soft); border-color: var(--accent); position: relative; }
</style>
