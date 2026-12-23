<script lang="ts">
  import { parseClosed, queryTree, toggled, type QueryLevel } from '../lib/queryFolders';
  import { session } from '../lib/session.svelte';
  import type { SavedQuery } from '../lib/types';
  import DeleteQueryDialog from './DeleteQueryDialog.svelte';

  const STORAGE_KEY = 'plumb.queryFolders.closed.v1';
  const INDENT_PX = 14;

  let { search }: { search: string } = $props();

  const boot = $derived(session.boot!);
  const favs = $derived(new Set(boot.favourites));
  const term = $derived(search.trim().toLowerCase());
  const byName = (a: SavedQuery, b: SavedQuery) => a.name.localeCompare(b.name);
  const favourites = $derived(boot.config.queries.filter((q) => favs.has(q.id)).toSorted(byName));
  const found = $derived(
    boot.config.queries
      .filter((q) => q.name.toLowerCase().includes(term) || q.id.includes(term) || q.tags?.some((t) => t.includes(term)))
      .toSorted((a, b) => Number(favs.has(b.id)) - Number(favs.has(a.id)) || byName(a, b)),
  );
  const tree = $derived(queryTree(boot.config.queries.filter((q) => !favs.has(q.id))));

  let closed = $state(load());
  let deleting = $state<SavedQuery | null>(null);

  function load(): string[] {
    try {
      return parseClosed(localStorage.getItem(STORAGE_KEY));
    } catch {
      return [];
    }
  }

  function toggle(path: string) {
    closed = toggled(closed, path);
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(closed));
    } catch {
      // Storage full or disabled: folders still open and close until the page reloads.
    }
  }
</script>

{#snippet item(q: SavedQuery, label: string, depth: number)}
  <li style:padding-left="{depth * INDENT_PX}px">
    <button class="ghost item" onclick={() => session.startFromSaved(q)} title={q.description ?? ''}>
      <span class="name">{label}</span>
      {#if q.tags?.length}<span class="tags muted">{q.tags.join(' · ')}</span>{/if}
    </button>
    <button
      class="ghost star delete"
      aria-label="Delete"
      disabled={session.configReadOnly}
      title={session.configReadOnly ? 'The team config comes from git and is read-only: delete Saved Queries in the repository' : `Delete “${q.name}”…`}
      onclick={() => (deleting = q)}>✕</button
    >
    <button class="ghost star" class:on={favs.has(q.id)} aria-label="Favourite" onclick={() => session.toggleFavourite(q.id)}
      >{favs.has(q.id) ? '★' : '☆'}</button
    >
  </li>
{/snippet}

{#snippet level(l: QueryLevel, depth: number)}
  {#each l.folders as f (f.path)}
    {@const open = !closed.includes(f.path)}
    <li style:padding-left="{depth * INDENT_PX}px">
      <button class="ghost folder" aria-expanded={open} onclick={() => toggle(f.path)} title={f.path} data-testid="query-folder">
        <span class="chevron" class:open aria-hidden="true">▸</span>
        <span class="name">{f.name}</span>
        <span class="tags muted">{f.count}</span>
      </button>
    </li>
    {#if open}{@render level(f, depth + 1)}{/if}
  {/each}
  {#each l.queries as { query, label } (query.id)}
    {@render item(query, label, depth)}
  {/each}
{/snippet}

<ul data-testid="saved-queries">
  {#if term}
    <!-- Matches are listed flat with their full names, so no closed folder hides one. -->
    {#each found as q (q.id)}
      {@render item(q, q.name, 0)}
    {:else}
      <li class="muted empty">No Saved Queries match</li>
    {/each}
  {:else if boot.config.queries.length}
    {#each favourites as q (q.id)}
      {@render item(q, q.name, 0)}
    {/each}
    {@render level(tree, 0)}
  {:else}
    <li class="muted empty">No Saved Queries yet: add YAML files under queries/</li>
  {/if}
</ul>

{#if deleting}<DeleteQueryDialog query={deleting} onclose={() => (deleting = null)} />{/if}

<style>
  ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 1px; }
  li { display: flex; align-items: stretch; }
  .item { flex: 1; text-align: left; display: flex; flex-direction: column; padding: 5px 6px; min-width: 0; }
  .folder { flex: 1; text-align: left; display: flex; align-items: center; gap: 6px; padding: 5px 6px; min-width: 0; font-weight: 600; }
  .folder .tags { font-weight: 400; }
  .chevron { color: var(--muted); font-size: 11px; }
  .chevron.open { transform: rotate(90deg); }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tags { font-size: 11px; }
  .star { padding: 0 6px; color: var(--muted); }
  .star.on { color: #eab308; }
  /* Kept out of the way until the row is pointed at or reached with the keyboard. */
  @media (hover: hover) {
    li:not(:hover, :focus-within) .delete { opacity: 0; }
  }
  .empty { padding: 8px 4px; font-size: 12px; }
</style>
