<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { stepRange } from '../lib/trail';
  import Icon from './Icon.svelte';
  import { PRESETS, describeRange, fromLocalInput, resolve, toLocalInput, type TimeRange } from '../lib/time';

  /** Gap between the button and the popover. */
  const GAP = 4;

  let open = $state(false);
  let trigger = $state<HTMLButtonElement>();
  let pop = $state<HTMLDivElement>();
  // Fixed to the window, so a header that clips its overflow can't cut the popover off.
  let place = $state('');
  const range = $derived(stepRange(session.trail!));
  /** The step has its own window (a Timeline), so the picker changes only it. */
  const ownWindow = $derived(!!session.step?.range);
  let from = $state('');
  let to = $state('');

  function set(r: TimeRange) {
    session.setRange(r);
    open = false;
  }

  function toggleOpen() {
    if (open || !trigger) {
      open = false;
      return;
    }
    const { start, end } = resolve(range);
    from = toLocalInput(start);
    to = toLocalInput(end);
    const r = trigger.getBoundingClientRect();
    place = `top: ${r.bottom + GAP}px; left: ${r.left}px`;
    open = true;
  }

  function applyCustom() {
    const start = fromLocalInput(from);
    const end = fromLocalInput(to);
    if (Number.isNaN(start) || Number.isNaN(end) || end <= start) {
      session.notify('The end of the range must be after its start', 'error');
      return;
    }
    set({ kind: 'absolute', start, end });
  }

  // The popover stays where it was placed: close it when the page under it moves.
  $effect(() => {
    if (!open) return;
    const close = (e: Event) => {
      if (!(e.target instanceof Node && pop?.contains(e.target))) open = false;
    };
    window.addEventListener('scroll', close, true);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('scroll', close, true);
      window.removeEventListener('resize', close);
    };
  });

  function onKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') open = false;
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="range">
  <button
    bind:this={trigger}
    onclick={toggleOpen}
    class:own={ownWindow}
    aria-haspopup="true"
    aria-expanded={open}
    title={ownWindow ? "This step's own window (the Timeline's). Changing it leaves the other steps alone." : 'Time range'}
    data-testid="range-button">{ownWindow ? 'Step: ' : ''}{describeRange(range)} ▾</button
  >
  <button class="ghost icon-btn" title="Re-run (resolves relative ranges to now)" aria-label="Re-run" onclick={() => session.refresh()} data-testid="rerun"
    ><Icon name="refresh" /></button
  >
  {#if open}
    <div class="pop" bind:this={pop} style={place} role="dialog" aria-label="Choose a time range" data-testid="range-pop">
      <div class="heading muted">Last</div>
      <div class="presets">
        {#each PRESETS as p (p.label)}
          <button class:active={range.kind === 'relative' && range.ms === p.ms} onclick={() => set({ kind: 'relative', ms: p.ms })}>{p.label}</button>
        {/each}
      </div>
      <div class="heading muted">Custom</div>
      <div class="custom">
        <label>From <input type="datetime-local" bind:value={from} /></label>
        <label>To <input type="datetime-local" bind:value={to} /></label>
        <button class="primary" onclick={applyCustom}>Apply</button>
      </div>
    </div>
    <button class="backdrop" aria-label="Close" onclick={() => (open = false)}></button>
  {/if}
</div>

<style>
  .range { display: flex; align-items: center; gap: 6px; }
  .range > button { white-space: nowrap; display: inline-flex; align-items: center; gap: 5px; }
  .icon-btn { padding: 4px 6px; }
  button.own { border-color: var(--accent); }
  .pop {
    position: fixed; z-index: 30; display: flex; flex-direction: column; gap: 6px;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); padding: 10px;
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.15);
  }
  .heading { font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; }
  .presets { display: grid; grid-template-columns: repeat(5, 1fr); gap: 4px; }
  .presets button { padding: 4px 7px; }
  .presets button.active { background: var(--accent-soft); border-color: var(--accent); }
  .custom { display: flex; gap: 8px; align-items: end; }
  .custom label { display: flex; flex-direction: column; gap: 2px; font-size: 12px; color: var(--muted); }
  .backdrop { position: fixed; inset: 0; z-index: 20; background: transparent; border: 0; cursor: default; }
</style>
