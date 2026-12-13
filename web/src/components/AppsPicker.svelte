<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { withContext } from '../lib/trail';

  let open = $state(false);
  const env = $derived(session.environment);
  const selected = $derived(session.trail?.ctx.apps ?? []);
  const summary = $derived(
    selected.length === 0 ? `All apps (${env?.apps.length ?? 0})` : selected.length === 1 ? selected[0] : `${selected.length} apps`,
  );

  function toggle(name: string) {
    const all = env?.apps.map((a) => a.name) ?? [];
    const current = selected.length === 0 ? all : selected;
    let next = current.includes(name) ? current.filter((a) => a !== name) : [...current, name];
    if (next.length === all.length) next = [];
    if (next.length === 0 && current.length === 1) return; // keep at least one
    session.update((t) => withContext(t, { apps: next }));
  }

  function only(name: string) {
    session.update((t) => withContext(t, { apps: [name] }));
    open = false;
  }
</script>

<div class="picker">
  <button onclick={() => (open = !open)} data-testid="apps-button">{summary} ▾</button>
  {#if open}
    <div class="pop" role="dialog">
      <button class="ghost all" onclick={() => { session.update((t) => withContext(t, { apps: [] })); open = false; }}>All apps</button>
      {#each env?.apps ?? [] as app (app.name)}
        <div class="row">
          <label>
            <input type="checkbox" checked={selected.length === 0 || selected.includes(app.name)} onchange={() => toggle(app.name)} />
            {app.label}
          </label>
          <button class="ghost only" onclick={() => only(app.name)}>only</button>
        </div>
        <div class="group mono muted">{app.logGroup}</div>
      {/each}
    </div>
    <button class="backdrop" aria-label="Close" onclick={() => (open = false)}></button>
  {/if}
</div>

<style>
  .picker { position: relative; }
  .pop {
    position: absolute; z-index: 30; top: calc(100% + 4px); left: 0; min-width: 300px;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius);
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.15); padding: 6px; max-height: 420px; overflow: auto;
  }
  .row { display: flex; align-items: center; justify-content: space-between; }
  .row label { display: flex; gap: 6px; align-items: center; padding: 3px 4px; }
  .group { padding: 0 4px 4px 26px; font-size: 11px; }
  .only { font-size: 11px; padding: 0 6px; }
  .all { width: 100%; text-align: left; }
  .backdrop { position: fixed; inset: 0; z-index: 20; background: transparent; border: 0; cursor: default; }
</style>
