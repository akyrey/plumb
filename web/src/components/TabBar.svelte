<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { tabLabel, type Tab } from '../lib/tabs';
  import { current } from '../lib/trail';

  const tabs = $derived(session.tabs!);
  const envLabels = $derived(new Map((session.boot?.catalog?.environments ?? []).map((e) => [e.name, e.label])));

  const MIDDLE_BUTTON = 1;

  function closeOnMiddleClick(e: MouseEvent, id: string) {
    if (e.button !== MIDDLE_BUTTON) return;
    e.preventDefault();
    session.closeTab(id);
  }

  function title(tab: Tab): string {
    const env = envLabels.get(tab.trail.ctx.env) ?? tab.trail.ctx.env;
    return `${tabLabel(tab)}\nNow at: ${current(tab.trail).label}\nEnvironment: ${env}\n\nMiddle-click to close`;
  }
</script>

<div class="tabs" role="tablist" aria-label="Open queries" data-testid="tabs">
  {#each tabs.list as tab (tab.id)}
    {@const active = tab.id === tabs.active}
    <div class="tab" class:active>
      <button
        class="label"
        role="tab"
        aria-selected={active}
        title={title(tab)}
        onclick={() => session.switchTab(tab.id)}
        onmousedown={(e) => e.button === MIDDLE_BUTTON && e.preventDefault()}
        onauxclick={(e) => closeOnMiddleClick(e, tab.id)}
        data-testid="tab">{tabLabel(tab)}</button
      >
      <button class="close" aria-label="Close {tabLabel(tab)}" title="Close this tab" onclick={() => session.closeTab(tab.id)} data-testid="tab-close">✕</button>
    </div>
  {/each}
  <button class="new" onclick={() => session.newQuery()} aria-label="New query" title="New tab, on the Endpoint health board when the team has one, else an empty query (the Environment, Apps and time range are kept)" data-testid="new-query"
    >+</button
  >
</div>

<style>
  /* The line under the tabs is an inset shadow, not a border: tabs cover it without overflowing the strip, so it never grows a vertical scrollbar. */
  .tabs { display: flex; align-items: flex-end; gap: 2px; box-shadow: inset 0 -1px 0 var(--border); overflow-x: auto; overflow-y: hidden; scrollbar-width: thin; flex-shrink: 0; }
  .tab { display: flex; align-items: center; border: 1px solid var(--border); border-bottom: none; border-radius: var(--radius) var(--radius) 0 0; background: var(--panel-2); max-width: 240px; min-width: 0; }
  .tab.active { background: var(--bg); border-color: var(--accent); border-bottom: 1px solid var(--bg); }
  .tab button { border: none; background: transparent; border-radius: 0; }
  .label { padding: 4px 4px 4px 10px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
  .tab:not(.active) .label { color: var(--muted); }
  .active .label { font-weight: 600; }
  .close { padding: 2px 6px; color: var(--muted); font-size: 11px; }
  .close:hover { color: var(--text); }
  .new { margin: 0 0 3px 4px; width: 26px; height: 26px; padding: 0; border: none; border-radius: 50%; background: transparent; color: var(--muted); font-size: 18px; line-height: 1; flex-shrink: 0; }
  .new:hover { background: var(--panel-2); color: var(--text); }
</style>
