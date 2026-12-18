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
  import { isChecked } from '../lib/selection';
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
  // Log Sources to show; empty shows all. Entries no Log Source matches always show.
  let shownSources = $state<string[]>([]);
  const sourceItems = $derived(session.cfg.sources.map((s) => ({ name: s.name, label: s.label ?? s.name, cls: sourceColorClass(session.cfg.sources, s.name) })));

  function showSources(next: string[]) {
    shownSources = next;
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
  const visible = $derived(events.filter((e) => !e.source || e.source === 'other' || isChecked(shownSources, e.source)));
  const rows = $derived(tailRows(visible));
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
    <span class="muted">{visible.length} shown{pending.length ? ` · ${pending.length} waiting` : ''}</span>
    {#if sampled}<span class="warn">sampled by CloudWatch (high volume)</span>{/if}
    <span class="spacer"></span>
    <MultiPicker items={sourceItems} selected={shownSources} noun="sources" onchange={showSources} align="right" testid="tail-sources" />
    {#if status === 'stopped'}
      <button onclick={() => start(spec)}>Restart</button>
    {:else}
      <button onclick={togglePause}>{paused ? 'Resume' : 'Pause'}</button>
      <button onclick={() => stop()}>Stop</button>
    {/if}
    <button class="ghost" onclick={() => ((events = []), (selectedKey = null))}>Clear</button>
    <button class="ghost" aria-label="Close" onclick={() => (session.tailOpen = false)}>✕</button>
  </div>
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
      <FacetsPanel {rows} note={events.length >= MAX_EVENTS ? `Counts cover the latest ${MAX_EVENTS} entries.` : ''} />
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
    <div class="muted empty">{status === 'live' ? 'Waiting for new entries…' : ''}</div>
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
</style>
