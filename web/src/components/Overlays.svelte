<script lang="ts">
  import { session } from '../lib/session.svelte';
</script>

{#if session.confirm}
  <div class="modal-backdrop">
    <div class="modal" role="alertdialog" aria-label="Confirm large query">
      <h3>⚠ Large production query</h3>
      <p>{session.confirm.text}</p>
      <div class="buttons">
        <button onclick={() => session.confirm?.answer(false)}>Cancel</button>
        <button class="danger" onclick={() => session.confirm?.answer(true)} data-testid="confirm-run">Run anyway</button>
      </div>
    </div>
  </div>
{/if}

<div class="toasts" aria-live="polite">
  {#each session.toasts as t (t.id)}
    <div class="toast" class:error={t.kind === 'error'}>{t.text}</div>
  {/each}
</div>

<style>
  .toasts { position: fixed; bottom: 16px; right: 16px; display: flex; flex-direction: column; gap: 6px; z-index: 60; }
  .toast {
    background: var(--text); color: var(--bg); padding: 8px 12px; border-radius: var(--radius);
    max-width: 420px; box-shadow: 0 6px 20px rgb(0 0 0 / 0.25);
  }
  .toast.error { background: var(--danger); color: #fff; }
</style>
