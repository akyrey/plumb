<script lang="ts">
  import { isChecked, selectionSummary, toggled, type PickerItem } from '../lib/selection';

  interface Props {
    items: PickerItem[];
    /** Selected names; empty means all. */
    selected: string[];
    /** Plural noun for the summary and the "All" row, e.g. "sources". */
    noun: string;
    onchange: (selected: string[]) => void;
    /** Which edge of the button the list lines up with. */
    align?: 'left' | 'right';
    testid?: string;
  }
  let { items, selected, noun, onchange, align = 'left', testid }: Props = $props();

  let open = $state(false);
  const summary = $derived(selectionSummary(items, selected, noun));
  const all = $derived(items.map((i) => i.name));

  function toggle(name: string) {
    const next = toggled(all, selected, name);
    if (next) onchange(next);
  }

  function choose(next: string[]) {
    onchange(next);
    open = false;
  }

  function onKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') open = false;
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="picker">
  <button class="trigger" onclick={() => (open = !open)} aria-haspopup="true" aria-expanded={open} data-testid={testid ? `${testid}-button` : undefined}
    >{summary} ▾</button
  >
  {#if open}
    <div class="pop" class:right={align === 'right'} role="dialog" aria-label="Choose {noun}" data-testid={testid ? `${testid}-list` : undefined}>
      <button class="ghost all" class:on={selected.length === 0} onclick={() => choose([])}>All {noun}</button>
      {#each items as item (item.name)}
        <div class="row">
          <label>
            <input type="checkbox" checked={isChecked(selected, item.name)} onchange={() => toggle(item.name)} />
            <span class={item.cls}>{item.label}</span>
          </label>
          <button class="ghost only" title="Show only {item.label}" aria-label="Show only {item.label}" onclick={() => choose([item.name])}>only</button>
        </div>
        {#if item.detail}<div class="detail mono muted">{item.detail}</div>{/if}
      {/each}
    </div>
    <button class="backdrop" aria-label="Close" onclick={() => (open = false)}></button>
  {/if}
</div>

<style>
  .picker { position: relative; }
  .pop {
    position: absolute; z-index: 30; top: calc(100% + 4px); left: 0; min-width: 220px;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius);
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.15); padding: 6px; max-height: 420px; overflow: auto;
  }
  .pop.right { left: auto; right: 0; }
  .row { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
  .row label { display: flex; gap: 6px; align-items: center; padding: 3px 4px; font-weight: 600; white-space: nowrap; }
  .detail { padding: 0 4px 4px 26px; font-size: 11px; }
  .only { font-size: 11px; padding: 0 6px; opacity: 0; }
  .row:hover .only, .only:focus-visible { opacity: 1; }
  .all { width: 100%; text-align: left; }
  .all.on { font-weight: 600; }
  .backdrop { position: fixed; inset: 0; z-index: 20; background: transparent; border: 0; cursor: default; }
</style>
