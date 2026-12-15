<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { goTo } from '../lib/trail';
  import { shareableLink } from '../lib/shell';

  const trail = $derived(session.trail!);

  const MIDDLE_BUTTON = 1;

  function closeOnMiddleClick(e: MouseEvent, index: number) {
    if (e.button !== MIDDLE_BUTTON) return;
    e.preventDefault();
    session.closeStep(index);
  }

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
  <button class="new" onclick={() => session.newQuery()} title="Start a new, empty query (the Environment, Apps and time range are kept)" data-testid="new-query"
    >+ New query</button
  >
  {#each trail.steps as step, i (step.id)}
    {#if i > 0}<span class="sep">›</span>{/if}
    <button
      class="crumb"
      class:active={i === trail.cursor}
      class:ahead={i > trail.cursor}
      class:rs={!!step.requestSet}
      onclick={() => session.update((t) => goTo(t, i))}
      onmousedown={(e) => e.button === MIDDLE_BUTTON && e.preventDefault()}
      onauxclick={(e) => closeOnMiddleClick(e, i)}
      title="{step.text}\n\nMiddle-click to close{i === trail.cursor ? ' (or ⌘W)' : ''}"
      data-testid="crumb">{step.label}</button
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
  .new { margin-right: 6px; font-weight: 600; color: var(--accent); }
  .spacer { flex: 1; }
</style>
