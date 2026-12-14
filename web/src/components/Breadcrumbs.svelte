<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { goTo } from '../lib/trail';
  import { shareableLink } from '../lib/shell';

  const trail = $derived(session.trail!);

  async function copyLink() {
    try {
      await navigator.clipboard.writeText(shareableLink(location));
      session.notify('Link to this Trail copied');
    } catch {
      session.notify('Could not access the clipboard', 'error');
    }
  }
</script>

<nav class="trail" aria-label="Trail" data-testid="trail">
  {#each trail.steps as step, i (step.id)}
    {#if i > 0}<span class="sep">›</span>{/if}
    <button
      class="crumb"
      class:active={i === trail.cursor}
      class:ahead={i > trail.cursor}
      class:rs={!!step.requestSet}
      onclick={() => session.update((t) => goTo(t, i))}
      title={step.text}>{step.label}</button
    >
  {/each}
  <span class="spacer"></span>
  <button class="ghost" onclick={copyLink} title="Copy a link that reopens this exact investigation">🔗 Copy link</button>
</nav>

<style>
  .trail { display: flex; align-items: center; gap: 4px; flex-wrap: wrap; }
  .crumb { border-radius: 999px; padding: 2px 10px; max-width: 320px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .crumb.active { background: var(--accent); border-color: var(--accent); color: #fff; }
  .crumb.ahead { opacity: 0.55; border-style: dashed; }
  .crumb.rs:not(.active) { border-color: var(--src-usage); }
  .sep { color: var(--muted); }
  .spacer { flex: 1; }
</style>
