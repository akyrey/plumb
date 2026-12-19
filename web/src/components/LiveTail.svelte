<script lang="ts">
  import { onDestroy } from 'svelte';
  import { tailURL } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import { entryColumns, tailRows } from '../lib/results';
  import type { TailEvent, TailTranslation, ApiErrorBody } from '../lib/types';
  import DataTable from './DataTable.svelte';
  import EntryDetail from './EntryDetail.svelte';
  import FacetsPanel from './FacetsPanel.svelte';
  import CollapseButton from './CollapseButton.svelte';
  import MultiPicker from './MultiPicker.svelte';
  import {
    applyToTrail,
    matchingIndexes,
    shownSources,
    tailFilterChips,
    tailFilterFor,
    withShownSources,
    withTailFilter,
    withoutTailFilters,
    type TailFilter,
    type TailFilterChip,
  } from '../lib/tailFilters';
  import { provideLocalFilter } from '../lib/tailMenu';
  import { sourceColorClass } from '../lib/sourceColors';
  import { layout } from '../lib/layout.svelte';

  const MAX_EVENTS = 2000;
  /** Live Tail is billed per minute: stop automatically after this long. */
  const AUTO_STOP_MS = 15 * 60_000;

  interface Shown extends TailEvent {
    key: number;
  }

  let events = $state<Shown[]>([]);
  let pending = $state<Shown[]>([]);
  let paused = $state(false);
  let meta = $state<TailTranslation | null>(null);
  let error = $state('');
  let status = $state<'connecting' | 'live' | 'stopped'>('connecting');
  let sampled = $state(false);
  // Local filters (D56): applied in the page to buffered and incoming entries,
  // without restarting the stream. The Log Source picker edits the Log Source ones.
  let filters = $state<TailFilter[]>([]);
  /** "Apply to query" asks first: it restarts the stream. */
  let confirmApply = $state(false);
  const chips = $derived(tailFilterChips(session.cfg, filters));
  const pickedSources = $derived(shownSources(session.cfg, filters));
  const sourceItems = $derived(session.cfg.sources.map((s) => ({ name: s.name, label: s.label ?? s.name, cls: sourceColorClass(session.cfg.sources, s.name) })));

  function showSources(next: string[]) {
    filters = withShownSources(filters, next);
  }

  provideLocalFilter((path, value, op, src) => {
    filters = withTailFilter(filters, tailFilterFor(session.cfg, path, value, op, src));
  });

  function removeChip(chip: TailFilterChip) {
    filters = withoutTailFilters(filters, chip.filters);
    if (!filters.length) confirmApply = false;
  }

  function applyToQuery() {
    confirmApply = false;
    const trail = session.trail;
    if (!trail) return;
    const next = applyToTrail(trail, session.cfg, filters);
    if (next === trail) {
      session.notify('These filters leave no Log Source to query', 'error');
      return;
    }
    filters = [];
    session.setTrail(next, { push: true });
  }
  /** Key of the selected event: indexes shift as new events arrive on top. */
  let selectedKey = $state<number | null>(null);
  let source: EventSource | null = null;
  let stopTimer: ReturnType<typeof setTimeout> | undefined;
  let seq = 0;

  const spec = $derived.by(() => {
    const t = session.trail!;
    const s = session.step!;
    return { environment: t.ctx.env, apps: t.ctx.apps, sources: s.sources, filters: s.filters, text: s.text };
  });
  const specKey = $derived(JSON.stringify(spec));
  const allRows = $derived(tailRows(events));
  const kept = $derived(matchingIndexes(session.cfg, filters, allRows));
  const visible = $derived(kept.map((i) => events[i]));
  const rows = $derived(kept.map((i, n) => ({ ...allRows[i], index: n })));
  const facetsNote = $derived(
    [
      events.length >= MAX_EVENTS ? `Counts cover the latest ${MAX_EVENTS} entries.` : '',
      filters.length ? `Counts cover the ${visible.length} entries the local filters show.` : '',
    ].filter(Boolean).join(' '),
  );
  const columns = $derived(entryColumns(session.cfg, rows));
  const selectedIndex = $derived(selectedKey === null ? -1 : visible.findIndex((e) => e.key === selectedKey));
  const selectedRow = $derived(selectedIndex < 0 ? null : rows[selectedIndex]);

  function stop(reason = '') {
    source?.close();
    source = null;
    clearTimeout(stopTimer);
    status = 'stopped';
    if (reason) error = reason;
  }

  function start(s: typeof spec) {
    stop();
    events = [];
    pending = [];
    selectedKey = null;
    error = '';
    meta = null;
    status = 'connecting';
    source = new EventSource(tailURL(s));
    source.addEventListener('meta', (e) => {
      meta = JSON.parse((e as MessageEvent).data);
      status = 'live';
    });
    source.addEventListener('batch', (e) => {
      const batch = JSON.parse((e as MessageEvent).data) as { events: TailEvent[]; sampled: boolean };
      sampled = batch.sampled;
      const add = batch.events.map((ev) => ({ ...ev, key: ++seq })).reverse();
      if (paused) pending = [...add, ...pending].slice(0, MAX_EVENTS);
      else events = [...add, ...events].slice(0, MAX_EVENTS);
    });
    source.addEventListener('failure', (e) => {
      const body = JSON.parse((e as MessageEvent).data) as ApiErrorBody;
      stop(body.message);
    });
    source.onerror = () => {
      if (status !== 'stopped') stop(status === 'connecting' ? 'Could not start Live Tail (check credentials, or select at most 10 apps).' : 'Live Tail connection closed.');
    };
    stopTimer = setTimeout(() => stop('Stopped automatically after 15 minutes (Live Tail is billed per minute). Press Restart to continue.'), AUTO_STOP_MS);
  }

  $effect(() => {
    void specKey;
    start(JSON.parse(specKey));
  });

  function togglePause() {
    paused = !paused;
    if (!paused) {
      events = [...pending, ...events].slice(0, MAX_EVENTS);
      pending = [];
    }
  }

  onDestroy(() => stop());
</script>

<section
  class="tail"
  data-testid="live-tail"
  style:height={layout.collapsed('tail') ? undefined : `${layout.size('tail') ?? 280}px`}
>
  <div class="head">
    <CollapseButton panel="tail" name="Live Tail" />
    <strong>Live Tail</strong>
    <span class="state state-{status}">{status === 'live' ? '● live' : status}</span>
    <span class="muted" data-testid="tail-count">{visible.length} shown{filters.length ? ` of ${events.length}` : ''}{pending.length ? ` · ${pending.length} waiting` : ''}</span>
    {#if sampled}<span class="warn">sampled by CloudWatch (high volume)</span>{/if}
    <span class="spacer"></span>
    <MultiPicker items={sourceItems} selected={pickedSources} noun="sources" onchange={showSources} align="right" testid="tail-sources" />
    {#if status === 'stopped'}
      <button onclick={() => start(spec)}>Restart</button>
    {:else}
      <button onclick={togglePause}>{paused ? 'Resume' : 'Pause'}</button>
      <button onclick={() => stop()}>Stop</button>
    {/if}
    <button class="ghost" onclick={() => ((events = []), (selectedKey = null))}>Clear</button>
    <button class="ghost" aria-label="Close" onclick={() => (session.tailOpen = false)}>✕</button>
  </div>
  {#if chips.length}
    <div class="local" data-testid="tail-filters">
      <span class="muted" title="Applied in the page to buffered and incoming entries: the stream keeps running">Local filters:</span>
      {#each chips as chip (chip.key)}
        <span class="chip" data-testid="tail-filter-chip">
          <span class="mono">{chip.label}</span>
          <button class="ghost x" aria-label="Remove local filter {chip.label}" onclick={() => removeChip(chip)}>✕</button>
        </span>
      {/each}
      <span class="spacer"></span>
      {#if confirmApply}
        <span class="warn">Restarts Live Tail: the {events.length} entries here are cleared and a new billed session starts.</span>
        <button onclick={applyToQuery} data-testid="tail-apply-confirm">Apply and restart</button>
        <button class="ghost" onclick={() => (confirmApply = false)}>Cancel</button>
      {:else}
        <button class="ghost" title="Turn these into Trail filters (restarts Live Tail)" onclick={() => (confirmApply = true)} data-testid="tail-apply">Apply to query…</button>
      {/if}
    </div>
  {/if}
  {#if !layout.collapsed('tail')}
  {#if meta}
    <div class="pattern muted">Filter pattern: <code>{meta.pattern || '(none: all entries)'}</code></div>
    {#if meta.dropped?.length}
      <div class="warn-box">Not applied in Live Tail: {meta.dropped.join('; ')}.</div>
    {/if}
  {/if}
  {#if error}<div class="err-box">{error}</div>{/if}
  {#if rows.length}
    <div class="table-wrap">
      <FacetsPanel {rows} note={facetsNote} />
      <DataTable
        {rows}
        {columns}
        entries
        selected={selectedRow ? selectedRow.index : null}
        onselect={(i) => (selectedKey = visible[i]?.key ?? null)}
        resetKey={specKey}
        testid="tail-table"
      />
      {#if selectedRow}
        <EntryDetail row={selectedRow} entries title="Live Tail entry" onclose={() => (selectedKey = null)} />
      {/if}
    </div>
  {:else}
    <div class="muted empty">{events.length ? 'No entries match the local filters.' : status === 'live' ? 'Waiting for new entries…' : ''}</div>
  {/if}
  {/if}
</section>

<style>
  .tail { flex-shrink: 0; min-height: 0; background: var(--panel); border: 1px solid var(--accent); border-radius: var(--radius); padding: 8px 10px; display: flex; flex-direction: column; gap: 6px; }
  .head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 12px; }
  .spacer { flex: 1; }
  .state-live { color: var(--ok); font-weight: 600; }
  .state-stopped { color: var(--muted); }
  .warn { color: var(--warn); font-weight: 600; }
  .pattern { font-size: 12px; }
  .table-wrap { display: flex; gap: 8px; flex: 1; min-height: 0; }
  .empty { padding: 12px; }
  .local { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-size: 12px; }
  .local .chip { display: inline-flex; align-items: center; gap: 2px; padding-right: 0; }
  .local .x { padding: 0 4px; }
</style>
