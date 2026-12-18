<script lang="ts">
  import { del, get, post } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import { decodeTrail, encodeTrail } from '../lib/trail';
  import type { HistoryEntry, SavedTrail } from '../lib/types';
  import { layout } from '../lib/layout.svelte';
  import CollapseButton from './CollapseButton.svelte';

  type Tab = 'queries' | 'history' | 'trails';
  let tab = $state<Tab>('queries');
  let search = $state('');
  let history = $state<HistoryEntry[]>([]);
  let trails = $state<SavedTrail[]>([]);
  let loadError = $state('');

  const boot = $derived(session.boot!);
  const favs = $derived(new Set(boot.favourites));
  const queries = $derived(
    boot.config.queries
      .filter((q) => {
        const s = search.trim().toLowerCase();
        return !s || q.name.toLowerCase().includes(s) || q.id.includes(s) || q.tags?.some((t) => t.includes(s));
      })
      .toSorted((a, b) => Number(favs.has(b.id)) - Number(favs.has(a.id)) || a.name.localeCompare(b.name)),
  );

  async function load(t: Tab) {
    tab = t;
    loadError = '';
    try {
      if (t === 'history') history = await get<HistoryEntry[]>('/api/history?limit=100');
      if (t === 'trails') trails = await get<SavedTrail[]>('/api/trails');
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err);
    }
  }

  function open(encoded: string) {
    const t = decodeTrail(encoded);
    if (!t) {
      session.notify('This Trail could not be read (saved by an older version?)', 'error');
      return;
    }
    session.openTrail(t);
  }

  async function saveTrail() {
    if (!session.trail) return;
    const name = prompt('Name this Trail');
    if (!name?.trim()) return;
    try {
      await post('/api/trails', { name, trail: encodeTrail(session.trail) });
      session.notify('Trail saved');
      await load('trails');
    } catch (err) {
      session.notify(err instanceof Error ? err.message : String(err), 'error');
    }
  }

  async function removeTrail(id: number) {
    try {
      await del(`/api/trails/${id}`);
      trails = trails.filter((t) => t.id !== id);
    } catch (err) {
      session.notify(err instanceof Error ? err.message : String(err), 'error');
    }
  }

  function when(iso: string): string {
    return new Date(iso).toLocaleString();
  }
</script>

{#if layout.collapsed('sidebar')}
<aside class="rail" data-testid="sidebar">
  <CollapseButton panel="sidebar" name="sidebar" direction="left" />
</aside>
{:else}
<aside data-testid="sidebar" style:width="{layout.size('sidebar')}px">
  <nav>
    <button class:active={tab === 'queries'} onclick={() => load('queries')}>Queries</button>
    <button class:active={tab === 'history'} onclick={() => load('history')}>History</button>
    <button class:active={tab === 'trails'} onclick={() => load('trails')}>Trails</button>
    <CollapseButton panel="sidebar" name="sidebar" direction="left" />
  </nav>
  {#if loadError}<div class="err-box">{loadError}</div>{/if}

  {#if tab === 'queries'}
    <input class="search" placeholder="Search queries or tags" bind:value={search} />
    <ul data-testid="saved-queries">
      {#each queries as q (q.id)}
        <li>
          <button class="ghost item" onclick={() => session.startFromSaved(q)} title={q.description ?? ''}>
            <span class="name">{q.name}</span>
            {#if q.tags?.length}<span class="tags muted">{q.tags.join(' · ')}</span>{/if}
          </button>
          <button
            class="ghost star"
            class:on={favs.has(q.id)}
            aria-label="Favourite"
            onclick={() => session.toggleFavourite(q.id)}>{favs.has(q.id) ? '★' : '☆'}</button
          >
        </li>
      {:else}
        <li class="muted empty">No Saved Queries {search ? 'match' : 'yet: add YAML files under queries/'}</li>
      {/each}
    </ul>
    <button
      class="new"
      onclick={() => session.newQuery()}
      >+ New ad-hoc query</button
    >
    <button
      class="new"
      onclick={() => session.openJobs()}
      title={boot.config.timeline?.jobs ? 'Runs, failures, retries and stuck Jobs per job name' : 'Needs timeline.jobs in plumb.yaml'}
      data-testid="open-jobs">Jobs explorer</button
    >
  {:else if tab === 'history'}
    <ul>
      {#each history as h (h.id)}
        <li>
          <button class="ghost item" onclick={() => open(h.trail)} title={h.query}>
            <span class="name">{h.title}</span>
            <span class="tags muted">{h.environment} · {when(h.createdAt)}</span>
          </button>
        </li>
      {:else}
        <li class="muted empty">Queries you run appear here.</li>
      {/each}
    </ul>
  {:else}
    <button class="new" onclick={saveTrail}>Save current Trail…</button>
    <ul>
      {#each trails as t (t.id)}
        <li>
          <button class="ghost item" onclick={() => open(t.trail)}>
            <span class="name">{t.name}</span>
            <span class="tags muted">{when(t.createdAt)}</span>
          </button>
          <button class="ghost star" aria-label="Delete" onclick={() => removeTrail(t.id)}>✕</button>
        </li>
      {:else}
        <li class="muted empty">Save a Trail to come back to an investigation.</li>
      {/each}
    </ul>
  {/if}
</aside>
{/if}

<style>
  aside {
    flex-shrink: 0; border-right: 1px solid var(--border); background: var(--panel);
    display: flex; flex-direction: column; gap: 8px; padding: 10px; overflow: auto;
  }
  nav { display: flex; gap: 4px; }
  nav button { flex: 1; padding: 4px; }
  nav :global(button.collapse) { flex: 0; }
  .rail { padding: 8px 4px; align-items: center; }
  nav button.active { background: var(--accent-soft); border-color: var(--accent); }
  .search { width: 100%; }
  ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 1px; }
  li { display: flex; align-items: stretch; }
  .item { flex: 1; text-align: left; display: flex; flex-direction: column; padding: 5px 6px; min-width: 0; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tags { font-size: 11px; }
  .star { padding: 0 6px; color: var(--muted); }
  .star.on { color: #eab308; }
  .empty { padding: 8px 4px; font-size: 12px; }
  .new { width: 100%; }
</style>
