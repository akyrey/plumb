<script lang="ts">
  import { untrack } from 'svelte';
  import { ApiError, post } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import type { Param } from '../lib/types';

  interface Props {
    text: string;
    sources: string[];
    params: Param[];
    name: string;
    onclose: () => void;
  }
  let { text, sources, params, name: initialName, onclose }: Props = $props();

  // The dialog starts from the step's name; later prop changes are ignored on purpose.
  const start = untrack(() => initialName);
  let name = $state(start);
  let description = $state('');
  let tags = $state('');
  let id = $state(slug(start));
  let error = $state('');
  let conflict = $state(false);

  function slug(s: string): string {
    return s.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 80);
  }

  async function save(overwrite: boolean) {
    error = '';
    try {
      const res = await post<{ id: string; path: string }>('/api/saved-queries', {
        id,
        overwrite,
        query: {
          name,
          description: description || undefined,
          tags: tags.split(',').map((t) => t.trim()).filter(Boolean),
          sources,
          params,
          query: text.trim() + '\n',
        },
      });
      session.notify(`Saved to ${res.path}. Commit it and open a PR to share it with the team.`);
      await session.loadBootstrap(false);
      onclose();
    } catch (err) {
      conflict = err instanceof ApiError && err.code === 'conflict';
      error = err instanceof Error ? err.message : String(err);
    }
  }
</script>

<div class="modal-backdrop">
  <div class="modal" role="dialog" aria-label="Save as Saved Query">
    <h3>Save as Saved Query</h3>
    <p class="muted">Writes <code>queries/{id || '…'}.yaml</code> into your team config clone. plumb never commits: open a PR to share it.</p>
    <label>Name <input bind:value={name} oninput={() => (id = slug(name))} /></label>
    <label>File name (id) <input class="mono" bind:value={id} /></label>
    <label>Description <input bind:value={description} /></label>
    <label>Tags (comma separated) <input bind:value={tags} /></label>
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
