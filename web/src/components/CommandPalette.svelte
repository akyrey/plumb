<script lang="ts">
  import { onMount } from 'svelte';
  import { get } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import { decodeTrail } from '../lib/trail';
  import { paletteItems, type PaletteItem } from '../lib/palette';
  import type { HistoryEntry, SavedTrail } from '../lib/types';

  /** Recent runs offered; the sidebar's History tab shows the same ones. */
  const HISTORY_LIMIT = 100;

  let input = $state('');
  let active = $state(0);
  let trails = $state<SavedTrail[]>([]);
  let history = $state<HistoryEntry[]>([]);
  let loadError = $state('');
  let inputEl: HTMLInputElement | undefined = $state();
  let listEl: HTMLUListElement | undefined = $state();

  const items = $derived(
    paletteItems(input, { cfg: session.cfg, favourites: session.boot?.favourites ?? [], trails, history }),
  );

  onMount(() => {
    inputEl?.focus();
    load();
  });

  // Trails and History live in the personal store; the palette still works without them.
  async function load() {
    const [t, h] = await Promise.allSettled([
      get<SavedTrail[]>('/api/trails'),
      get<HistoryEntry[]>(`/api/history?limit=${HISTORY_LIMIT}`),
    ]);
    if (t.status === 'fulfilled') trails = t.value;
    if (h.status === 'fulfilled') history = h.value;
    const failed = [t, h].find((r) => r.status === 'rejected');
    if (failed?.status === 'rejected') {
      loadError = `Trails and History unavailable: ${failed.reason instanceof Error ? failed.reason.message : String(failed.reason)}`;
    }
  }

  function close() {
    session.paletteOpen = false;
  }

  function openEncoded(encoded: string) {
    const t = decodeTrail(encoded);
    if (!t) {
      session.notify('This Trail could not be read (saved by an older version?)', 'error');
      return;
    }
    session.openTrail(t);
  }

  function run(item: PaletteItem) {
    close();
    const a = item.action;
    switch (a.kind) {
      case 'view':
        if (a.view === 'blank') session.openBlank();
        else if (a.view === 'board') session.openBoard();
        else session.openJobs();
        return;
      case 'saved': {
        const q = session.savedQuery(a.queryId);
        if (q) session.startFromSaved(q);
        return;
      }
      case 'trail':
        openEncoded(a.encoded);
        return;
      case 'find':
        session.openFind(a.filter, a.timeline);
        return;
      case 'profile':
        session.openProfile(a.field, a.value);
    }
  }

  function move(delta: number) {
    if (!items.length) return;
    active = (active + delta + items.length) % items.length;
    listEl?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({ block: 'nearest' });
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'ArrowDown') move(1);
    else if (e.key === 'ArrowUp') move(-1);
    else if (e.key === 'Enter' && items[active]) run(items[active]);
    else if (e.key === 'Escape') close();
    else return;
    e.preventDefault();
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="modal-backdrop" onclick={(e) => e.target === e.currentTarget && close()}>
  <div class="palette" role="dialog" aria-label="Command palette" data-testid="palette">
    <input
      bind:this={inputEl}
      bind:value={input}
      oninput={() => (active = 0)}
      {onkeydown}
      placeholder="Search queries, Trails, History — or paste a request id, Job id or other value"
      role="combobox"
      aria-expanded="true"
      aria-controls="palette-list"
      aria-activedescendant={items[active] ? `palette-${active}` : undefined}
      data-testid="palette-input"
    />
    {#if loadError}<div class="muted note">{loadError}</div>{/if}
    <ul id="palette-list" role="listbox" bind:this={listEl}>
      {#each items as item, i (item.key)}
        {#if i === 0 || items[i - 1].group !== item.group}
          <li class="group" role="presentation">{item.group}</li>
        {/if}
        <li
          id="palette-{i}"
          role="option"
          aria-selected={i === active}
          class:active={i === active}
          data-index={i}
          data-testid="palette-item"
          onmousemove={() => (active = i)}
          onclick={() => run(item)}
        >
          <span class="label">{item.label}</span>
          {#if item.hint}<span class="hint muted">{item.hint}</span>{/if}
        </li>
      {:else}
        <li class="muted empty">Nothing matches.</li>
      {/each}
    </ul>
    <div class="keys muted">↑↓ to move · ↵ to open in a new tab · esc to close</div>
  </div>
</div>

<style>
  .modal-backdrop { place-items: start center; padding-top: 12vh; }
  .palette {
    background: var(--panel); border: 1px solid var(--border); border-radius: 10px;
    width: min(640px, calc(100vw - 32px)); max-height: 70vh; display: flex; flex-direction: column;
    box-shadow: 0 20px 50px rgb(0 0 0 / 0.3); overflow: hidden;
  }
  input { border: none; border-bottom: 1px solid var(--border); border-radius: 0; padding: 12px 14px; font-size: 15px; outline: none; }
  ul { list-style: none; margin: 0; padding: 4px 0; overflow-y: auto; }
  .group { padding: 8px 14px 2px; font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }
  [role='option'] { display: flex; align-items: baseline; gap: 10px; padding: 6px 14px; cursor: pointer; }
  [role='option'].active { background: var(--accent-soft); }
  .label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .hint { margin-left: auto; font-size: 12px; white-space: nowrap; }
  .empty, .note { padding: 8px 14px; }
  .keys { border-top: 1px solid var(--border); padding: 6px 14px; font-size: 11px; }
</style>
