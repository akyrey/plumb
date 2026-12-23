<script lang="ts">
  // Field facets beside a table of entries: the top values of useful fields
  // among the loaded rows. Clicking a value opens the value menu (Filter /
  // Exclude / Group by), so drilling in makes a normal Trail step.
  import { session } from '../lib/session.svelte';
  import { layout } from '../lib/layout.svelte';
  import { facetPaths } from '../lib/facetPaths.svelte';
  import { computeFacets, FACET_TOP, facetSpecs, splitTop, type Facet, type FacetValue } from '../lib/facets';
  import { formatCount, type DisplayRow } from '../lib/results';
  import { sourceColorClass } from '../lib/sourceColors';
  import { sourceLabel } from '../lib/sourceLabel';
  import { menuScope } from '../lib/tailMenu';
  import CollapseButton from './CollapseButton.svelte';
  import Splitter from './Splitter.svelte';

  interface Props {
    rows: DisplayRow[];
    /** Shown above the facets, e.g. that they cover only the loaded rows. */
    note?: string;
  }
  let { rows, note = '' }: Props = $props();

  const facets = $derived(computeFacets(session.cfg, facetSpecs(session.cfg, rows, facetPaths.paths), rows));
  let expanded = $state<string[]>([]);
  let newPath = $state('');
  let el: HTMLElement | undefined = $state();
  const scoped = menuScope();

  function toggle(key: string) {
    expanded = expanded.includes(key) ? expanded.filter((k) => k !== key) : [...expanded, key];
  }

  function openMenu(e: MouseEvent, facet: Facet, v: FacetValue) {
    session.menu = scoped({ x: e.clientX, y: e.clientY, path: facet.spec.field, value: v.value });
  }

  function addPath(e: SubmitEvent) {
    e.preventDefault();
    facetPaths.add(newPath);
    newPath = '';
  }

  const percent = (count: number, total: number) => (total ? (count / total) * 100 : 0);
</script>

{#if layout.collapsed('facets')}
  <div class="facets collapsed" data-testid="facets">
    <CollapseButton panel="facets" name="field facets" direction="left" />
  </div>
{:else}
  <aside class="facets" data-testid="facets" bind:this={el} style:width="{layout.size('facets') ?? 240}px">
    <div class="head">
      <CollapseButton panel="facets" name="field facets" direction="left" />
      <strong>Fields</strong>
      <span class="muted">{formatCount(rows.length)} rows</span>
    </div>
    {#if note}<div class="note" data-testid="facets-note">{note}</div>{/if}
    {#each facets as facet (facet.spec.key)}
      {@const { shown, hidden } = splitTop(facet.values, FACET_TOP, expanded.includes(facet.spec.key))}
      <section class="facet" data-testid="facet-{facet.spec.key}">
        <div class="facet-head">
          <span class="label" title={facet.spec.field}>{facet.spec.label}</span>
          {#if facet.missing}<span class="muted missing" title="Rows without this field">{formatCount(facet.missing)} missing</span>{/if}
          {#if facet.spec.removable}
            <button class="ghost remove" aria-label="Remove facet {facet.spec.label}" onclick={() => facetPaths.remove(facet.spec.field)}>✕</button>
          {/if}
        </div>
        {#each shown as v (v.value)}
          <button class="value" title="{facet.spec.kind === 'source' ? sourceLabel(session.cfg.sources, v.value) : v.value}: {v.count}" onclick={(e) => openMenu(e, facet, v)}>
            <span class="bar" style:width="{percent(v.count, facet.total)}%"></span>
            {#if facet.spec.kind === 'source'}
              <span class="name"><span class="src {sourceColorClass(session.cfg.sources, v.value)}">{sourceLabel(session.cfg.sources, v.value)}</span></span>
            {:else}
              <span class="name mono">{v.value}</span>
            {/if}
            <span class="count">{formatCount(v.count)}</span>
          </button>
        {/each}
        {#if hidden}
          <button class="ghost more" onclick={() => toggle(facet.spec.key)}>{hidden} more</button>
        {:else if facet.values.length > FACET_TOP}
          <button class="ghost more" onclick={() => toggle(facet.spec.key)}>Show fewer</button>
        {/if}
      </section>
    {/each}
    <form class="add" onsubmit={addPath}>
      <input class="mono" placeholder="Add a field path, e.g. ctx.job" aria-label="Field path to add as a facet" bind:value={newPath} data-testid="facet-add" />
      <button type="submit" disabled={!newPath.trim()}>Add</button>
    </form>
  </aside>
  <Splitter panel="facets" axis="x" label="Resize field facets" measure={() => el?.offsetWidth ?? 240} />
{/if}

<style>
  .facets {
    flex-shrink: 0; overflow: auto; background: var(--panel); border: 1px solid var(--border);
    border-radius: var(--radius); padding: 6px 8px; display: flex; flex-direction: column; gap: 8px; font-size: 12px;
  }
  .facets.collapsed { padding: 4px 0; }
  .head { display: flex; align-items: center; gap: 6px; }
  .note { color: var(--warn); }
  .facet { display: flex; flex-direction: column; gap: 1px; }
  .facet-head { display: flex; align-items: baseline; gap: 6px; padding-bottom: 2px; }
  .label { font-weight: 600; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .missing { font-size: 11px; }
  .remove { padding: 0 4px; }
  .value {
    position: relative; display: flex; gap: 6px; align-items: center; text-align: left; border: 0;
    background: transparent; padding: 2px 4px; border-radius: 3px; overflow: hidden;
  }
  .value:hover { background: var(--panel-2); }
  .value:hover .name { color: var(--accent); text-decoration: underline; }
  .bar { position: absolute; left: 0; top: 0; bottom: 0; background: var(--accent-soft); pointer-events: none; }
  .name { position: relative; flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .count { position: relative; font-variant-numeric: tabular-nums; color: var(--muted); }
  .more { align-self: flex-start; padding: 0 4px; color: var(--accent); }
  .add { display: flex; gap: 4px; margin-top: auto; }
  .add input { flex: 1; min-width: 0; font-size: 12px; }
</style>
