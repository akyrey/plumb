<script lang="ts">
  import { onDestroy } from 'svelte';
  import type { Timeline } from '../lib/timeline';
  import { visibleTicks } from '../lib/timeline';
  import { hitTest, layoutTimeline, type Hit } from '../lib/timelineLayout';
  import { drawTimeline, readPalette } from '../lib/timelineDraw';
  import { sourceLabel } from '../lib/sourceLabel';
  import type { TimelineAlign } from '../lib/trail';
  import type { LogSource } from '../lib/types';
  import { formatOffset } from '../lib/timelineLayout';

  interface Props {
    timeline: Timeline;
    /** Request ids in display order. */
    order: string[];
    align: TimelineAlign;
    minLevel: number;
    height: number;
    sources: LogSource[];
    httpSource?: string;
    incomplete: Set<string>;
    selected: number | null;
    onselect: (row: number) => void;
    /** Open one Request of a stacked view as its own Timeline step. */
    onopen: (requestId: string, at: number) => void;
  }
  let { timeline, order, align, minLevel, height, sources, httpSource, incomplete, selected, onselect, onopen }: Props = $props();

  const AXIS_H = 20;
  const GUTTER = 190;
  /** The accessible entry list stops here; the table below lists everything. */
  const A11Y_ENTRY_CAP = 300;
  /** Matches the tooltip's max-width in the styles below. */
  const TIP_W = 280;

  let viewport: HTMLDivElement;
  let canvas: HTMLCanvasElement;
  let width = $state(600);
  let scrollTop = $state(0);
  let hover = $state<{ hit: Hit; x: number; y: number } | null>(null);
  let themeTick = $state(0);

  const layout = $derived(layoutTimeline(timeline, { order, align, geometry: { width, gutter: GUTTER } }));
  /** Shrinks to the rows when they need less than the panel's height. */
  const fitHeight = $derived(Math.min(height, AXIS_H + layout.height + 1));
  const viewHeight = $derived(Math.max(0, fitHeight - AXIS_H));
  const single = $derived(layout.mode === 'single');
  const byId = $derived(new Map(timeline.requests.map((r) => [r.id, r])));

  const observer = new ResizeObserver(([e]) => (width = Math.floor(e.contentRect.width)));
  const dark = matchMedia('(prefers-color-scheme: dark)');
  const onTheme = () => themeTick++;
  dark.addEventListener('change', onTheme);
  onDestroy(() => {
    observer.disconnect();
    dark.removeEventListener('change', onTheme);
  });

  $effect(() => {
    observer.observe(viewport);
  });

  $effect(() => {
    void themeTick;
    const dpr = devicePixelRatio || 1;
    const h = AXIS_H + viewHeight;
    resizeCanvas(Math.floor(width * dpr), Math.floor(h * dpr), width, h);
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    drawTimeline(ctx, layout, timeline, {
      width,
      axisH: AXIS_H,
      viewTop: scrollTop,
      viewHeight,
      minLevel,
      selectedRow: selected,
      incomplete,
      httpSource,
      aligned: layout.mode === 'stacked' && align === 'aligned',
      palette: readPalette(canvas, sources),
    });
  });

  /** Setting a canvas size clears and reallocates it: only do so when it changes (not on scroll). */
  function resizeCanvas(pixelW: number, pixelH: number, cssW: number, cssH: number) {
    if (canvas.width === pixelW && canvas.height === pixelH) return;
    canvas.width = pixelW;
    canvas.height = pixelH;
    canvas.style.width = `${cssW}px`;
    canvas.style.height = `${cssH}px`;
  }

  function hitAt(e: MouseEvent): Hit | null {
    const rect = canvas.getBoundingClientRect();
    const y = e.clientY - rect.top - AXIS_H;
    if (y < 0) return null;
    return hitTest(layout, timeline, e.clientX - rect.left, y + scrollTop, minLevel, httpSource);
  }

  function onmove(e: MouseEvent) {
    const hit = hitAt(e);
    const rect = viewport.getBoundingClientRect();
    // The tooltip sits in the scrolled content, so place it in content coordinates.
    hover = hit ? { hit, x: e.clientX - rect.left + viewport.scrollLeft, y: e.clientY - rect.top + viewport.scrollTop } : null;
    canvas.style.cursor = hit && (hit.kind === 'tick' || (hit.kind === 'label' && !single) || hit.kind === 'attempt') ? 'pointer' : 'default';
  }

  function onclick(e: MouseEvent) {
    const hit = hitAt(e);
    if (!hit) return;
    if (hit.kind === 'tick') onselect(hit.tick.row);
    else if (hit.kind === 'label' && !single) openRequest(hit.requestId);
    else if (hit.kind === 'attempt') selectAttempt(hit.requestId, hit.jobId, hit.attempt);
  }

  function openRequest(id: string) {
    const r = byId.get(id);
    if (r) onopen(id, r.firstEntry);
  }

  /** Selects the first line of a Job attempt, so the table shows it. */
  function selectAttempt(requestId: string, jobId: string, index: number) {
    const r = byId.get(requestId);
    const a = r?.jobs.find((j) => j.id === jobId)?.attempts[index];
    const tick = a && r?.ticks.find((t) => t.lane.endsWith(`|job:${jobId}`) && t.t >= a.start && t.t <= a.end);
    if (tick) onselect(tick.row);
  }

  const duration = (start: number, end: number) => formatOffset(end - start).replace(/^\+/, '') || '0';

  function tooltip(hit: Hit): string {
    const r = byId.get(hit.requestId);
    if (!r) return '';
    switch (hit.kind) {
      case 'label':
        return `${r.id}\n${duration(r.start, r.end)} total · ${r.jobs.length} job(s) · ${r.errors} error(s)${incomplete.has(r.id) ? '\nPossibly incomplete: the row limit was reached. Open it to load all its entries.' : ''}${single ? '' : '\nClick to open its timeline'}`;
      case 'tick':
        return `${new Date(hit.tick.t).toISOString().slice(11, 23)} · ${sourceLabel(sources, hit.tick.source || 'other')}${r.apps.length > 1 ? ` · ${hit.tick.app}` : ''}\n${hit.tick.message.slice(0, 160)}`;
      case 'attempt': {
        const job = r.jobs.find((j) => j.id === hit.jobId)!;
        const a = job.attempts[hit.attempt];
        const state = { ok: 'finished', failed: 'failed', open: 'no finish seen' }[a.status];
        return `${job.name} · attempt ${hit.attempt + 1} of ${job.attempts.length}\n${duration(a.start, a.end)} · ${state}${a.openStart ? ' · start not seen' : ''}\n${job.id}`;
      }
      case 'http':
        return `HTTP · ${hit.span.app}\n${duration(hit.span.start, hit.span.end)}${hit.span.exact ? '' : ' (inferred from WEB entries)'}`;
    }
  }

  const entryList = $derived(single && timeline.requests[0] ? visibleTicks(timeline.requests[0], minLevel).slice(0, A11Y_ENTRY_CAP) : []);
</script>

<div class="viewport" bind:this={viewport} style:height="{fitHeight}px" onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)} data-testid="timeline">
  <canvas
    bind:this={canvas}
    class="canvas"
    aria-hidden="true"
    onmousemove={onmove}
    onmouseleave={() => (hover = null)}
    {onclick}
  ></canvas>
  <div class="spacer" style:height="{Math.max(0, layout.height - viewHeight)}px"></div>
  {#if hover}
    <div class="tip" style:left="{Math.max(0, Math.min(hover.x + 12, width - TIP_W))}px" style:top="{hover.y + 14}px" role="tooltip">{tooltip(hover.hit)}</div>
  {/if}
</div>

<ul class="sr-only" aria-label={single ? 'Entries of this Request' : 'Requests in this timeline'}>
  {#if single}
    {#each entryList as t (t.row)}
      <li><button onclick={() => onselect(t.row)}>{new Date(t.t).toISOString().slice(11, 23)} {sourceLabel(sources, t.source)} {t.message.slice(0, 80)}</button></li>
    {/each}
  {:else}
    {#each order as id (id)}
      {@const r = byId.get(id)}
      {#if r}
        <li>
          <button onclick={() => openRequest(id)} data-testid="timeline-request">
            Open timeline of Request {id}: {duration(r.start, r.end)} total, {r.jobs.length} jobs, {r.errors} errors{incomplete.has(id) ? ', possibly incomplete' : ''}
          </button>
        </li>
      {/if}
    {/each}
  {/if}
</ul>

<style>
  .viewport { position: relative; overflow: auto; border-top: 1px solid var(--border); }
  .canvas { position: sticky; top: 0; left: 0; display: block; }
  .tip {
    position: absolute; z-index: 5; max-width: 280px; white-space: pre-wrap; pointer-events: none;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius);
    padding: 4px 8px; font-size: 11px; box-shadow: 0 6px 16px rgb(0 0 0 / 0.18);
  }
  .sr-only {
    position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden;
    clip-path: inset(50%); white-space: nowrap; border: 0;
  }
</style>
