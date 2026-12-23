<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { canonicalOf } from '../lib/trail';
  import { SOURCE } from '../lib/results';
  import { sourceLabel } from '../lib/sourceLabel';
  import { isBinColumn } from '../lib/insightsText';
  import { parseBin, parseInsightsTime } from '../lib/time';
  import { canProfile, fieldLabel } from '../lib/profile';

  const m = $derived(session.menu);
  const step = $derived(session.step);
  const saved = $derived(session.savedQuery(step?.queryId));
  const canonical = $derived(
    m && step && session.boot ? canonicalOf(session.cfg, m.path, m.source ? [m.source] : step.sources) : undefined,
  );
  const followUps = $derived((saved?.followUps ?? []).map((fu, i) => ({ fu, i })).filter(({ fu }) => m?.row && fu.on === m.path));
  const isBin = $derived(!!m && isBinColumn(m.path));
  /** A Log Source facet: Filter / Exclude change the step's Log Sources. */
  const isSource = $derived(!!m && m.path === SOURCE);
  const knownSource = $derived(!!m && session.cfg.sources.some((s) => s.name === m.value));
  /** A request id taken from an entry: it can open that Request's Timeline. */
  const canOpenTimeline = $derived(
    !!m && !!m.value && m.at !== undefined && !Number.isNaN(m.at) && (canonical ?? m.path) === session.cfg.requestIdField,
  );
  /** A value from a row with a @timestamp (an entry, not a stats row): show every entry around that time. */
  const canOpenAround = $derived(!!m && m.at !== undefined && !Number.isNaN(m.at));
  /** A value of a raw entry (not a stats or pattern row): its field can be grouped by Message Pattern. */
  const canGroupByPattern = $derived(!!m && !m.row && canOpenAround && !step?.pattern);
  /** Opened inside Live Tail: offer local filters, and say which actions restart the stream (D56). */
  const local = $derived(m?.local && !isBin && (!isSource || knownSource) ? m.local : undefined);
  const restarts = $derived(m?.local ? ' (restarts Live Tail)' : '');
  /** A value of a profiled Canonical Field (an account, an API key): it can open that profile (D55). */
  const profileField = $derived(m && m.value && canonical && canProfile(session.cfg, canonical) ? canonical : undefined);
  const shown = $derived(m && isSource ? sourceLabel(session.cfg.sources, m.value) : (m?.value ?? ''));
  const short = $derived(shown.length > 40 ? shown.slice(0, 40) + '…' : shown);

  function close() {
    session.menu = null;
  }

  function act(fn: () => void) {
    fn();
    close();
  }

  function zoomBin() {
    if (!m) return;
    const start = parseInsightsTime(m.value);
    const size = parseBin(m.path.slice(4, -1));
    if (!Number.isNaN(start) && !Number.isNaN(size)) session.zoomTo(start, start + size);
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(m?.value ?? '');
      session.notify('Value copied');
    } catch {
      session.notify('Could not access the clipboard', 'error');
    }
  }
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && close()} />

{#if m}
  <button class="backdrop" aria-label="Close menu" onclick={close}></button>
  <div class="menu" role="menu" style:left="{Math.min(m.x, innerWidth - 300)}px" style:top="{Math.min(m.y, innerHeight - 260)}px" data-testid="value-menu">
    <div class="head mono">
      {m.path}{#if canonical}<span class="chip canon" title="Canonical Field: applies across Log Sources">{session.cfg.canonicalFields[canonical]?.label ?? canonical}</span>{/if}
    </div>
    <div class="value mono muted">{short || '(empty)'}</div>
    {#if local}
      <div class="section muted">In Live Tail only: the stream keeps running</div>
      <button role="menuitem" data-testid="menu-tail-show" onclick={() => act(() => local('eq'))}>Show only this value</button>
      <button role="menuitem" data-testid="menu-tail-hide" onclick={() => act(() => local('neq'))}>Hide this value</button>
      <div class="section muted">Change the query: restarts Live Tail</div>
    {/if}
    {#if isBin}
      <button role="menuitem" onclick={() => act(zoomBin)}>Zoom into this time bin</button>
    {:else if isSource}
      {#if knownSource}
        <button role="menuitem" onclick={() => act(() => session.narrowSources(m.value, 'eq'))}>Filter: = this value{restarts}</button>
        <button role="menuitem" onclick={() => act(() => session.narrowSources(m.value, 'neq'))}>Exclude this value{restarts}</button>
      {/if}
    {:else}
      <button role="menuitem" onclick={() => act(() => session.filter(m.path, m.value, 'eq', m.source))}>Filter: = this value{restarts}</button>
      <button role="menuitem" onclick={() => act(() => session.filter(m.path, m.value, 'neq', m.source))}>Exclude this value{restarts}</button>
      <button role="menuitem" onclick={() => act(() => session.groupBy(m.path, m.source))}>Group by {canonical ? (session.cfg.canonicalFields[canonical]?.label ?? canonical) : 'this field'}</button>
      {#if canGroupByPattern}
        <button role="menuitem" data-testid="menu-group-by-pattern" onclick={() => act(() => session.groupByPattern(m.path))}>Group by pattern of this field</button>
      {/if}
    {/if}
    {#if canOpenTimeline}
      <button role="menuitem" class="follow" data-testid="open-timeline" onclick={() => act(() => session.openTimeline(m.value, m.at!))}>
        Open timeline of this Request
      </button>
    {/if}
    {#if profileField}
      <button role="menuitem" class="follow" data-testid="menu-open-profile" onclick={() => act(() => session.openProfile(profileField, m.value))}>
        Open {fieldLabel(session.cfg, profileField)} profile
      </button>
    {/if}
    {#if canOpenAround}
      <button role="menuitem" data-testid="menu-open-around" onclick={() => act(() => session.openAround(m.at!))}>
        Show all logs around this time
      </button>
    {/if}
    {#if m.row}
      <button role="menuitem" onclick={() => act(() => session.showEntries(m.row!))}>Show entries for this row</button>
    {/if}
    {#each followUps as { fu, i } (i)}
      <button role="menuitem" class="follow" onclick={() => act(() => session.followUp(i, m.row!))}>
        ↳ {fu.label}{fu.requestSet ? ' (Request Set)' : ''}
      </button>
    {/each}
    <button role="menuitem" onclick={() => act(copy)}>Copy value</button>
  </div>
{/if}

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; background: transparent; border: 0; cursor: default; }
  .menu {
    position: fixed; z-index: 41; width: 290px; background: var(--panel); border: 1px solid var(--border);
    border-radius: var(--radius); box-shadow: 0 10px 30px rgb(0 0 0 / 0.2); padding: 6px; display: flex; flex-direction: column;
  }
  .head { font-weight: 600; padding: 2px 6px; display: flex; gap: 6px; align-items: center; word-break: break-all; }
  .canon { font-family: system-ui; font-size: 11px; border-color: var(--accent); }
  .value { padding: 0 6px 6px; border-bottom: 1px solid var(--border); margin-bottom: 4px; word-break: break-all; }
  .menu button { text-align: left; border: 0; background: transparent; padding: 5px 8px; }
  .menu button:hover { background: var(--accent-soft); }
  .follow { color: var(--accent); }
  .section { font-size: 11px; padding: 4px 8px 2px; }
</style>
