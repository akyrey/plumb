<script lang="ts">
  import { post } from '../lib/api';
  import { DEFAULT_LIMIT, MAX_LIMIT, session } from '../lib/session.svelte';
  import { describeFilter, removeFilter, replaceCurrent, toInput } from '../lib/trail';
  import { formatCount } from '../lib/results';
  import { resolve } from '../lib/time';
  import { kindOf, kindOptions, reconcileParams, upsertParam, valuesFor, withKind, type ParamKind } from '../lib/params';
  import type { Param, RunResponse } from '../lib/types';
  import SaveQueryDialog from './SaveQueryDialog.svelte';
  import CollapseButton from './CollapseButton.svelte';
  import { layout } from '../lib/layout.svelte';

  const step = $derived(session.step!);
  const cfg = $derived(session.cfg);
  const saved = $derived(session.savedQuery(step.queryId));
  const running = $derived(session.run.phase === 'starting' || session.run.phase === 'running');

  let text = $state('');
  let values = $state<Record<string, string>>({});
  // Declarations chosen so far, including ones the text no longer uses, so a
  // variable keeps its type while the user retypes it.
  let declared = $state<Param[]>([]);
  let compiled = $state('');
  let showCompiled = $state(false);
  let saving = $state(false);
  let lastStepId = '';

  // Reset the drafts whenever the current step changes.
  $effect(() => {
    if (step.id !== lastStepId) {
      lastStepId = step.id;
      text = step.text;
      values = { ...(step.paramValues ?? {}) };
      declared = [...(step.params ?? [])];
      showCompiled = false;
    }
  });

  // One input per {{placeholder}} in the text, guessed when not declared.
  const params = $derived(reconcileParams(text, declared, cfg.canonicalFields));
  const paramValues = $derived(valuesFor(params, values));

  const edited = $derived(
    text !== step.text ||
      JSON.stringify(paramValues) !== JSON.stringify(valuesFor(params, step.paramValues ?? {})) ||
      JSON.stringify(params) !== JSON.stringify(step.params ?? []),
  );

  function run() {
    session.update((t) => replaceCurrent(t, { text, params, paramValues }), { push: false, force: true });
  }

  function setKind(p: Param, kind: ParamKind) {
    declared = upsertParam(declared, withKind(p, kind));
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      run();
    }
  }

  function toggleSource(name: string) {
    const all = cfg.sources.map((s) => s.name);
    const current = step.sources.length ? step.sources : all;
    let next = current.includes(name) ? current.filter((s) => s !== name) : [...current, name];
    if (next.length === all.length) next = [];
    if (next.length === 0 && current.length === 1) return;
    session.update((t) => replaceCurrent(t, { sources: next }), { push: false });
  }

  function setLimit(limit: number) {
    session.update((t) => replaceCurrent(t, { limit }), { push: false });
  }

  async function toggleCompiled() {
    showCompiled = !showCompiled;
    if (!showCompiled) return;
    const { start, end } = resolve(session.trail!.ctx.range);
    try {
      const res = await post<RunResponse>('/api/compile', {
        input: { ...toInput(step), text, params, paramValues },
        mode: step.mode,
        start,
        end,
      });
      compiled = res.query;
    } catch (err) {
      compiled = `Error: ${err instanceof Error ? err.message : String(err)}`;
    }
  }

  async function copy(value: string) {
    try {
      await navigator.clipboard.writeText(value);
      session.notify('Copied');
    } catch {
      session.notify('Could not access the clipboard', 'error');
    }
  }
</script>

<section
  class="editor"
  class:danger={session.danger}
  class:collapsed={layout.collapsed('editor')}
  style:height={!layout.collapsed('editor') && layout.size('editor') ? `${layout.size('editor')}px` : undefined}
  data-testid="editor"
>
  <div class="title">
    <CollapseButton panel="editor" name="query editor" />
    <h2>{step.label}</h2>
    {#if saved && step.label !== saved.name}<span class="muted">from “{saved.name}”</span>{/if}
    {#if step.mode === 'entries'}<span class="chip">listing entries</span>{/if}
    {#if layout.collapsed('editor')}
      <span class="muted desc">{step.filters.length ? `${step.filters.length} filter${step.filters.length > 1 ? 's' : ''}` : ''}</span>
      <span class="spacer"></span>
      {#if running}
        <button class="danger" onclick={() => session.cancel()}>Cancel</button>
      {:else}
        <button class="primary" onclick={run} data-testid="run">Run{edited ? ' (edited)' : ''}</button>
      {/if}
      <button class:active={session.tailOpen} onclick={() => (session.tailOpen = !session.tailOpen)} data-testid="tail-toggle"
        >{session.tailOpen ? '■ Stop Live Tail' : '▶ Live Tail'}</button
      >
    {:else if saved?.description}<span class="muted desc">{saved.description}</span>{/if}
  </div>

  {#if !layout.collapsed('editor')}

  <div class="row">
    <span class="muted label">Sources</span>
    {#each cfg.sources as src (src.name)}
      <button
        class="chip src-toggle src-{src.name}"
        class:off={step.sources.length > 0 && !step.sources.includes(src.name)}
        onclick={() => toggleSource(src.name)}>{src.label ?? src.name}</button
      >
    {/each}
  </div>

  {#if step.filters.length || step.requestSet}
    <div class="row" data-testid="filters">
      <span class="muted label">Filters</span>
      {#each step.filters as f, i (i)}
        <span class="chip filter" class:neq={f.op === 'neq'}>
          {describeFilter(cfg, f)}
          <button class="ghost x" aria-label="Remove filter" onclick={() => session.update((t) => removeFilter(t, cfg, i))}>✕</button>
        </span>
      {/each}
      {#if step.requestSet}
        <span class="chip rs" class:warn={step.requestSet.count < step.requestSet.total || step.requestSet.saturated}>
          Request Set: {formatCount(step.requestSet.count)} of {formatCount(step.requestSet.total)}{step.requestSet.saturated ? '+' : ''}
          requests{step.requestSet.count < step.requestSet.total ? ' (most recent, capped)' : ''}
        </span>
      {/if}
    </div>
  {/if}

  {#if params.length}
    <div class="row params" data-testid="params">
      {#each params as p (p.name)}
        <div class="param" data-testid="param-{p.name}">
          <span class="param-head">
            <label class="muted" for="param-{p.name}">{p.label ?? p.name}{p.required ? ' *' : ''}</label>
            <select
              class="kind"
              value={kindOf(p)}
              onchange={(e) => setKind(p, e.currentTarget.value as ParamKind)}
              aria-label="Type of {p.name}"
              title="How this variable is filled in"
            >
              {#each kindOptions(p, cfg.canonicalFields) as o (o.kind)}<option value={o.kind}>{o.label}</option>{/each}
            </select>
          </span>
          {#if p.values?.length}
            <select id="param-{p.name}" bind:value={values[p.name]}>
              <option value="">{p.default ? `default (${p.default})` : '—'}</option>
              {#each p.values as v (v)}<option value={v}>{v}</option>{/each}
            </select>
          {:else}
            <input
              id="param-{p.name}"
              bind:value={values[p.name]}
              placeholder={p.default ?? (p.field ? cfg.canonicalFields[p.field]?.label : '')}
              inputmode={p.type === 'int' ? 'numeric' : undefined}
              onkeydown={onKey}
            />
          {/if}
        </div>
      {/each}
    </div>
  {/if}

  <textarea
    class="mono"
    rows={Math.min(10, Math.max(3, text.split('\n').length))}
    bind:value={text}
    onkeydown={onKey}
    spellcheck="false"
    aria-label="Insights query"
    data-testid="query-text"></textarea>

  <div class="row actions">
    {#if running}
      <button class="danger" onclick={() => session.cancel()}>Cancel</button>
    {:else}
      <button class="primary" onclick={run} data-testid="run">Run{edited ? ' (edited)' : ''} <span class="kbd">⌘↵</span></button>
    {/if}
    <select value={step.limit ?? DEFAULT_LIMIT} onchange={(e) => setLimit(Number(e.currentTarget.value))} title="Maximum rows returned">
      <option value={DEFAULT_LIMIT}>{formatCount(DEFAULT_LIMIT)} rows</option>
      <option value={MAX_LIMIT}>{formatCount(MAX_LIMIT)} rows (max)</option>
    </select>
    <button onclick={toggleCompiled}>{showCompiled ? 'Hide' : 'Show'} generated query</button>
    <button onclick={() => (saving = true)}>Save as Saved Query…</button>
    <button class:active={session.tailOpen} onclick={() => (session.tailOpen = !session.tailOpen)} data-testid="tail-toggle"
      >{session.tailOpen ? '■ Stop Live Tail' : '▶ Live Tail'}</button
    >
    {#if session.busy}<span class="muted">{session.busy}</span>{/if}
  </div>

  {#if showCompiled}
    <div class="compiled">
      <pre class="mono">{compiled}</pre>
      <button class="ghost" onclick={() => copy(compiled)}>Copy</button>
    </div>
  {/if}
  {/if}
</section>

{#if saving}
  <SaveQueryDialog text={text} sources={step.sources} {params} name={step.label} onclose={() => (saving = false)} />
{/if}

<style>
  .editor { background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); padding: 10px; display: flex; flex-direction: column; gap: 8px; }
  .editor { overflow: auto; flex-shrink: 0; }
  .editor.collapsed { padding: 6px 10px; }
  .editor.danger { border-color: var(--danger); }
  .spacer { flex: 1; }
  .title { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  h2 { font-size: 15px; margin: 0; }
  .desc { font-size: 12px; }
  .row { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .label { width: 56px; font-size: 12px; }
  .src-toggle { cursor: pointer; font-weight: 600; }
  .src-toggle.off { opacity: 0.4; text-decoration: line-through; }
  .filter.neq { border-color: var(--danger); }
  .x { padding: 0 2px; font-size: 10px; }
  .rs { border-color: var(--src-usage); }
  .rs.warn { background: var(--warn-soft); border-color: var(--warn); }
  .params { align-items: flex-start; }
  .param { display: flex; flex-direction: column; font-size: 12px; gap: 2px; }
  .param-head { display: flex; align-items: center; gap: 4px; }
  .kind { font-size: 11px; padding: 0 2px; }
  textarea { width: 100%; resize: vertical; line-height: 1.5; }
  .kbd { opacity: 0.7; font-size: 11px; margin-left: 4px; }
  .active { background: var(--accent-soft); border-color: var(--accent); }
  .compiled { display: flex; gap: 8px; align-items: flex-start; }
  .compiled pre { flex: 1; margin: 0; padding: 8px; background: var(--panel-2); border-radius: var(--radius); white-space: pre-wrap; }
</style>
