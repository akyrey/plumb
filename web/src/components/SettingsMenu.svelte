<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { layout } from '../lib/layout.svelte';
  import Icon from './Icon.svelte';

  // The header's gear menu: rarely used actions, kept off the header row.

  let open = $state(false);
  let reloading = $state(false);

  function run(action: () => void) {
    open = false;
    action();
  }

  async function reload() {
    open = false;
    reloading = true;
    try {
      await session.loadBootstrap(true);
      if (session.boot?.configError) session.notify('Team config has errors: see the banner', 'error');
      else session.notify('Team config and log groups reloaded');
    } finally {
      reloading = false;
    }
  }

  function onKeydown(e: KeyboardEvent) {
    if (open && e.key === 'Escape') open = false;
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="menu">
  <button
    class="ghost trigger"
    class:spinning={reloading}
    title="Settings"
    aria-label="Settings"
    aria-haspopup="menu"
    aria-expanded={open}
    onclick={() => (open = !open)}
    data-testid="settings-button"><Icon name="settings" size={18} /></button
  >
  {#if open}
    <div class="pop" role="menu" data-testid="settings-menu">
      <button class="ghost item" role="menuitem" onclick={() => run(() => session.openTeamConfig())} data-testid="open-team-config">
        <Icon name="settings" /> Team config…
      </button>
      <button class="ghost item" role="menuitem" onclick={() => run(() => session.openTeamConfig('source'))} title="Use plumb's own team config, a folder, or a git repository" data-testid="open-config-source">
        <span class="blank"></span> Team config source…
      </button>
      <button class="ghost item" role="menuitem" onclick={reload} title="Re-read plumb.yaml and the Saved Queries, and list the log groups again" data-testid="reload-config">
        <Icon name="refresh" /> Reload config
      </button>
      <div class="sep"></div>
      <button class="ghost item" role="menuitem" onclick={() => run(() => layout.reset())} title="Expand every panel and restore default sizes" data-testid="reset-layout">
        <span class="blank"></span> Reset layout
      </button>
    </div>
    <button class="backdrop" aria-label="Close" onclick={() => (open = false)}></button>
  {/if}
</div>

<style>
  .menu { position: relative; }
  .trigger { display: inline-flex; align-items: center; padding: 4px 6px; color: var(--muted); }
  .trigger:hover { color: var(--text); }
  .spinning :global(svg) { animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .pop {
    position: absolute; z-index: 30; top: calc(100% + 4px); right: 0; min-width: 200px;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius);
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.15); padding: 4px; display: flex; flex-direction: column;
  }
  .item { display: flex; align-items: center; gap: 8px; text-align: left; padding: 5px 8px; white-space: nowrap; }
  .blank { width: 16px; flex-shrink: 0; }
  .sep { border-top: 1px solid var(--border); margin: 4px 0; }
  .backdrop { position: fixed; inset: 0; z-index: 20; background: transparent; border: 0; cursor: default; }
</style>
