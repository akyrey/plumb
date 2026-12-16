<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { stepRange } from '../lib/trail';
  import Icon from './Icon.svelte';
  import { PRESETS, describeRange, fromLocalInput, resolve, toLocalInput, type TimeRange } from '../lib/time';

  let open = $state(false);
  const range = $derived(stepRange(session.trail!));
  /** The step has its own window (a Timeline), so the picker changes only it. */
  const ownWindow = $derived(!!session.step?.range);
  let from = $state('');
  let to = $state('');

  function set(r: TimeRange) {
    session.setRange(r);
    open = false;
  }

  function openCustom() {
    const { start, end } = resolve(range);
    from = toLocalInput(start);
    to = toLocalInput(end);
    open = !open;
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
</script>

<div class="range">
  <div class="presets">
    {#each PRESETS as p (p.label)}
      <button
        class:active={range.kind === 'relative' && range.ms === p.ms}
        onclick={() => set({ kind: 'relative', ms: p.ms })}>{p.label}</button
      >
    {/each}
  </div>
  <button
    onclick={openCustom}
    class:own={ownWindow}
    title={ownWindow ? "This step's own window (the Timeline's). Changing it leaves the other steps alone." : 'Custom range'}
    data-testid="range-button">{ownWindow ? 'Step: ' : ''}{describeRange(range)} ▾</button
  >
  <button class="ghost icon-btn" title="Re-run (resolves relative ranges to now)" aria-label="Re-run" onclick={() => session.refresh()} data-testid="rerun"
    ><Icon name="refresh" /></button
  >
  {#if open}
    <div class="pop">
      <label>From <input type="datetime-local" bind:value={from} /></label>
      <label>To <input type="datetime-local" bind:value={to} /></label>
      <button class="primary" onclick={applyCustom}>Apply</button>
    </div>
  {/if}
</div>

<style>
  .range { display: flex; align-items: center; gap: 6px; position: relative; }
  .presets { display: flex; }
  .icon-btn { display: inline-flex; align-items: center; padding: 4px 6px; }
  .presets button { border-radius: 0; margin-left: -1px; padding: 4px 7px; }
  .presets button:first-child { border-radius: var(--radius) 0 0 var(--radius); }
  .presets button:last-child { border-radius: 0 var(--radius) var(--radius) 0; }
  .presets button.active { background: var(--accent-soft); border-color: var(--accent); position: relative; }
  .pop {
    position: absolute; top: calc(100% + 4px); right: 0; z-index: 30; display: flex; gap: 8px; align-items: end;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); padding: 10px;
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.15);
  }
  button.own { border-color: var(--accent); }
  .pop label { display: flex; flex-direction: column; gap: 2px; font-size: 12px; color: var(--muted); }
</style>
