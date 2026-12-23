<script lang="ts">
  import { untrack } from 'svelte';
  import { ApiError, post } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import type { Param, SavedQuery } from '../lib/types';

  interface Props {
    text: string;
    sources: string[];
    params: Param[];
    name: string;
    /** The Saved Query to change; a new one is saved when absent. */
    editing?: SavedQuery;
    onclose: () => void;
  }
  let { text, sources, params, name: initialName, editing, onclose }: Props = $props();

  // The dialog starts from the step's name; later prop changes are ignored on purpose.
  const start = untrack(() => editing ?? { id: slug(initialName), name: initialName, description: '', tags: [] });
  let name = $state(start.name);
  let description = $state(start.description ?? '');
  let tags = $state((start.tags ?? []).join(', '));
  let id = $state(start.id);
  const title = $derived(editing ? 'Update Saved Query' : 'Save as Saved Query');
  let error = $state('');
  let conflict = $state(false);

  function slug(s: string): string {
    return s.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 80);
  }

  async function saveNew(query: Omit<SavedQuery, 'id'>, overwrite: boolean): Promise<string> {
    const res = await post<{ path: string }>('/api/saved-queries', { id, overwrite, query });
    await session.loadBootstrap(false);
    return res.path;
  }

  async function save(overwrite: boolean) {
    error = '';
    const query = {
      name: name.trim(),
      description: description.trim() || undefined,
      tags: tags.split(',').map((t) => t.trim()).filter(Boolean),
      sources,
      params,
      query: text.trim() + '\n',
    };
    try {
      const path = editing ? await session.editSaved(editing, query) : await saveNew(query, overwrite);
      session.notify(`Saved to ${path}. Commit it and open a PR to share it with the team.`);
      onclose();
    } catch (err) {
      conflict = !editing && err instanceof ApiError && err.code === 'conflict';
      error = err instanceof Error ? err.message : String(err);
    }
  }
</script>

<div class="modal-backdrop">
  <div class="modal" role="dialog" aria-label={title}>
    <h3>{title}</h3>
    {#if editing}
      <p class="muted">Changes the file of <code>{id}</code> in your team config clone; its follow-ups and comments stay. plumb never commits: open a PR to share it.</p>
    {:else}
      <p class="muted">Writes <code>queries/{id || '…'}.yaml</code> into your team config clone. plumb never commits: open a PR to share it.</p>
    {/if}
    <label>Name <input bind:value={name} oninput={() => !editing && (id = slug(name))} /></label>
    {#if !editing}<label>File name (id) <input class="mono" bind:value={id} /></label>{/if}
    <label>Description <input bind:value={description} /></label>
    <label>Tags (comma separated) <input bind:value={tags} /></label>
    <p class="muted">Log Sources: {sources.length ? sources.join(', ') : 'all'}</p>
    <pre class="mono">{text}</pre>
    {#if error}<div class="err-box">{error}</div>{/if}
    <div class="buttons">
      <button onclick={onclose}>Cancel</button>
      {#if conflict}<button class="danger" onclick={() => save(true)}>Overwrite</button>{/if}
      <button class="primary" disabled={!name.trim() || !id} onclick={() => save(false)}>Save</button>
    </div>
  </div>
</div>

<style>
  label { display: flex; flex-direction: column; gap: 2px; font-size: 12px; color: var(--muted); }
  label input { color: var(--text); }
  pre { background: var(--panel-2); padding: 8px; border-radius: var(--radius); max-height: 160px; overflow: auto; margin: 0; }
</style>
