<script lang="ts">
  import { onDestroy } from 'svelte';
  import { tailURL } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import { parseMessage } from '../lib/json';
  import { formatTime } from '../lib/time';
  import type { TailEvent, TailTranslation, ApiErrorBody } from '../lib/types';
  import JsonTree from './JsonTree.svelte';
  import CollapseButton from './CollapseButton.svelte';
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
  let hidden = $state<Record<string, boolean>>({});
  let expanded = $state<number | null>(null);
  let source: EventSource | null = null;
  let stopTimer: ReturnType<typeof setTimeout> | undefined;
  let seq = 0;

  const spec = $derived.by(() => {
    const t = session.trail!;
    const s = session.step!;
    return { environment: t.ctx.env, apps: t.ctx.apps, sources: s.sources, filters: s.filters, text: s.text };
  });
  const specKey = $derived(JSON.stringify(spec));
  const visible = $derived(events.filter((e) => !hidden[e.source ?? 'other']));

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
    {#each session.cfg.sources as s (s.name)}
      <label class="chip"><input type="checkbox" checked={!hidden[s.name]} onchange={() => (hidden[s.name] = !hidden[s.name])} /> {s.label ?? s.name}</label>
    {/each}
    {#if status === 'stopped'}
      <button onclick={() => start(spec)}>Restart</button>
    {:else}
      <button onclick={togglePause}>{paused ? 'Resume' : 'Pause'}</button>
      <button onclick={() => stop()}>Stop</button>
    {/if}
    <button class="ghost" onclick={() => (events = [])}>Clear</button>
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
  <ul class="events">
    {#each visible as ev (ev.key)}
      <li>
        <button class="line mono" onclick={() => (expanded = expanded === ev.key ? null : ev.key)}>
          <span class="muted">{formatTime(ev.timestamp)}</span>
          <span class="src src-{ev.source ?? 'other'}">{ev.source ?? 'other'}</span>
          <span class="msg">{ev.message}</span>
        </button>
        {#if expanded === ev.key}
          <div class="expanded">
            <JsonTree value={parseMessage(ev.message) ?? { message: ev.message }} source={ev.source} />
          </div>
        {/if}
      </li>
    {:else}
      <li class="muted empty">{status === 'live' ? 'Waiting for new entries…' : ''}</li>
    {/each}
  </ul>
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
  .events { list-style: none; margin: 0; padding: 0; flex: 1; min-height: 0; overflow: auto; }
  .line { all: unset; display: flex; gap: 8px; cursor: pointer; padding: 2px 0; width: 100%; border-bottom: 1px solid var(--border); }
  .line:hover { background: var(--panel-2); }
  .msg { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 1; }
  .expanded { padding: 6px 12px; background: var(--panel-2); }
  .empty { padding: 12px; }
</style>
