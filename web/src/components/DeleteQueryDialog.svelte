<script lang="ts">
  import { session } from '../lib/session.svelte';
  import type { SavedQuery } from '../lib/types';

  let { query, onclose }: { query: SavedQuery; onclose: () => void } = $props();

  let error = $state('');
  let deleting = $state(false);

  async function remove() {
    error = '';
    deleting = true;
    try {
      const path = await session.deleteSaved(query);
      session.notify(`Deleted ${path}. Commit it and open a PR to delete it for the team.`);
      onclose();
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      deleting = false;
    }
  }
</script>

<div class="modal-backdrop">
  <div class="modal" role="alertdialog" aria-label="Delete Saved Query">
    <h3>Delete “{query.name}”?</h3>
    <p class="muted">
      Deletes the file of <code>{query.id}</code> from your team config folder. plumb keeps no copy: only git can bring it back, if it was
      committed. Tabs opened from it keep their text.
    </p>
    {#if error}<div class="err-box">{error}</div>{/if}
    <div class="buttons">
      <button onclick={onclose}>Cancel</button>
      <button class="danger" disabled={deleting} onclick={remove}>Delete</button>
    </div>
  </div>
</div>
