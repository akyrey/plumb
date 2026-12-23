<script lang="ts">
  // A profile (D55): how one value of a profiled
  // Canonical Field is doing over the current Environment, Apps and range.
  // Every figure opens a normal Trail step in a new tab.
  import { session } from '../lib/session.svelte';
  import { exceptionRows, fieldLabel, profileValue, summarizeProfile, topBy, trendChart, type Drill, type ProfileEndpoint } from '../lib/profile';
  import type { ProfilesConfig } from '../lib/types';
  import { formatBytes, formatCount } from '../lib/results';
  import { sourceLabel } from '../lib/sourceLabel';
  import { formatTime } from '../lib/time';
  import Chart from './Chart.svelte';

  const { profiles }: { profiles: ProfilesConfig } = $props();

  /** Endpoints and counterpart values listed per table. */
  const TOP = 10;
  const CHART_HEIGHT = 140;

  const run = $derived(session.run);
  const trend = $derived(session.histogram);
  const exc = $derived(session.extra);
  const step = $derived(session.step!);
  const field = $derived(step.profile ?? '');
  const value = $derived(profileValue(step));
  const label = $derived(fieldLabel(session.cfg, field));
  const summary = $derived(summarizeProfile(run.rows, profiles, field));
  const busiest = $derived(topBy(summary.endpoints, 'requests', TOP));
  const failing = $derived(topBy(summary.endpoints, 'errors', TOP));
  const chart = $derived(trend.phase === 'done' ? trendChart(trend.rows) : null);
  const exceptions = $derived(exceptionRows(exc.rows));
  const hasExceptions = $derived(!!profiles.exceptionSources[field]?.length);
  const scanned = $derived((run.stats?.bytesScanned ?? 0) + (trend.stats?.bytesScanned ?? 0) + (exc.stats?.bytesScanned ?? 0));
  const busy = $derived(run.phase === 'starting' || run.phase === 'running');
  const failingQuery = $derived(session.savedQuery(profiles.failing));

  function pct(v: number): string {
    return v === 0 ? '0%' : v < 0.1 ? '<0.1%' : `${v.toFixed(1)}%`;
  }

  function drill(d: Drill) {
    session.openProfileDrill(d);
  }
</script>

{#snippet endpointTable(title: string, rows: ProfileEndpoint[], testid: string)}
  <div class="card">
    <h3>{title}</h3>
    {#if rows.length}
      <table data-testid={testid}>
        <thead><tr><th>Endpoint</th><th class="num">Requests</th><th class="num">5xx</th><th class="num">4xx</th></tr></thead>
        <tbody>
          {#each rows as e (e.endpoint)}
            <tr>
              <td class="mono"><button class="link" title="Open {label} {value}'s entries of this Endpoint in a new tab" onclick={() => drill({ endpoint: e.endpoint })} data-testid="profile-endpoint">{e.endpoint}</button></td>
              <td class="num">{formatCount(e.requests)}</td>
              <td class="num">
                {#if e.serverErrors}<button class="link err" title="Open these 5xx entries in a new tab" onclick={() => drill({ endpoint: e.endpoint, status: '5xx' })}>{formatCount(e.serverErrors)}</button>{:else}0{/if}
              </td>
              <td class="num">
                {#if e.clientErrors}<button class="link" title="Open these 4xx entries in a new tab" onclick={() => drill({ endpoint: e.endpoint, status: '4xx' })}>{formatCount(e.clientErrors)}</button>{:else}0{/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {:else}
      <div class="muted small">None</div>
    {/if}
  </div>
{/snippet}

<section class="profile" data-testid="profile">
  <div class="head">
    <h2>{label} <span class="mono">{value}</span></h2>
    <span class="muted">profile, from {sourceLabel(session.cfg.sources, profiles.source)}</span>
    {#if busy}<span class="muted"><span class="spin">◌</span> Running…</span>{/if}
    {#if run.phase === 'done'}
      <span class="muted" title="Billed by Logs Insights: the profile's queries (totals, trend{hasExceptions ? ', exceptions' : ''})"
        >scanned <strong>{formatBytes(scanned)}</strong></span
      >
    {/if}
    <span class="spacer"></span>
    <button class={run.held ? 'primary' : ''} onclick={() => session.refresh()} disabled={busy} data-testid="profile-run">{run.held ? 'Run profile' : '⟳ Refresh'}</button>
  </div>

  {#if run.held}
    <div class="warn-box" data-testid="profile-held">
      Not run on its own: this is {session.environment?.label ?? 'a production Environment'} over more than the default range, which may scan a lot of
      data. Narrow the time range, or <strong>Run profile</strong>.
    </div>
  {/if}
  {#if run.error}
    <div class={run.phase === 'cancelled' ? 'warn-box' : 'err-box'}>{run.error}</div>
  {/if}

  {#if run.phase === 'done' && summary.total.requests === 0}
    <div class="empty muted">No Requests of {label} {value} in {sourceLabel(session.cfg.sources, profiles.source)} for this range and these Apps.</div>
  {:else if run.phase === 'done'}
    <div class="tiles">
      <button class="tile" title="Open all of {label} {value}'s entries in a new tab" onclick={() => drill({})} data-testid="profile-requests">
        <span class="muted">Requests</span><strong>{formatCount(summary.total.requests)}</strong>
      </button>
      <button class="tile" class:bad={summary.total.serverErrors > 0} title="Open the 5xx entries in a new tab" onclick={() => drill({ status: '5xx' })} data-testid="profile-5xx">
        <span class="muted">5xx</span><strong>{pct(summary.total.serverErrorPct)}</strong><span class="muted small">{formatCount(summary.total.serverErrors)}</span>
      </button>
      <button class="tile" title="Open the 4xx entries in a new tab" onclick={() => drill({ status: '4xx' })} data-testid="profile-4xx">
        <span class="muted">4xx</span><strong>{pct(summary.total.clientErrorPct)}</strong><span class="muted small">{formatCount(summary.total.clientErrors)}</span>
      </button>
      {#each summary.counterparts as c (c.field)}
        <div class="tile static"><span class="muted">{fieldLabel(session.cfg, c.field)}s</span><strong>{formatCount(c.values.filter((v) => v.value !== '').length)}</strong></div>
      {/each}
      {#if failingQuery && summary.total.serverErrors > 0}
        <button class="tile action" title="Collect the 5xx Requests and open {failingQuery.name} on them, as a Request Set, in a new tab" onclick={() => session.openProfileFailing()} data-testid="profile-failing">
          <span class="muted">Failing Requests</span><strong>{failingQuery.name} →</strong>
        </button>
      {/if}
    </div>
  {/if}

  <div class="card">
    <h3>Requests over time <span class="muted small">Requests, 5xx and 4xx · drag to zoom</span></h3>
    {#if chart}
      <Chart xs={chart.xs} series={chart.series} height={CHART_HEIGHT} onselect={(s, e) => session.zoomTo(s, e)} />
    {:else if trend.phase === 'error'}
      <div class="err small">{trend.error}</div>
    {:else}
      <div class="muted small chart-empty">{trend.phase === 'running' || busy ? '…' : 'No data'}</div>
    {/if}
  </div>

  {#if run.phase === 'done' && summary.total.requests > 0}
    <div class="grid">
      {@render endpointTable('Top Endpoints by volume', busiest, 'profile-busiest')}
      {@render endpointTable('Top Endpoints by errors', failing, 'profile-failing-endpoints')}

      {#each summary.counterparts as c (c.field)}
        {@const other = fieldLabel(session.cfg, c.field)}
        <div class="card">
          <h3>{other}s <span class="muted small">seen with it</span></h3>
          <table data-testid="profile-counterparts">
            <thead><tr><th>{other}</th><th class="num">Requests</th><th class="num">5xx</th><th><span class="visually-hidden">Profile</span></th></tr></thead>
            <tbody>
              {#each c.values.slice(0, TOP) as v (v.value)}
                <tr>
                  <td class="mono"><button class="link" title="Open these entries in a new tab" onclick={() => drill({ counterpart: { field: c.field, value: v.value } })}>{v.value || '(none)'}</button></td>
                  <td class="num">{formatCount(v.requests)}</td>
                  <td class="num">{formatCount(v.serverErrors)}</td>
                  <td class="actions">
                    {#if v.value}<button class="ghost" title="Open {other} {v.value}'s profile in a new tab" onclick={() => session.openProfile(c.field, v.value)}>profile →</button>{/if}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
          {#if c.values.length > TOP}<div class="muted small">and {c.values.length - TOP} more</div>{/if}
        </div>
      {/each}

      <div class="card">
        <h3>Recent exceptions <span class="muted small">by class</span></h3>
        {#if !hasExceptions}
          <div class="muted small">No Log Source has both the exception_class and the {field} Canonical Fields.</div>
        {:else if exc.phase === 'error'}
          <div class="err small">{exc.error}</div>
        {:else if exceptions.length}
          <table data-testid="profile-exceptions">
            <thead><tr><th>Class</th><th class="num">Count</th><th>Last seen</th></tr></thead>
            <tbody>
              {#each exceptions as e (e.cls)}
                <tr>
                  <td class="mono"><button class="link" title="Open these exceptions in a new tab" onclick={() => session.openProfileException(e.cls)}>{e.cls}</button></td>
                  <td class="num">{formatCount(e.count)}</td>
                  <td class="muted">{Number.isNaN(e.lastSeen) ? '' : formatTime(e.lastSeen)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        {:else}
          <div class="muted small">{exc.phase === 'done' ? 'None' : '…'}</div>
        {/if}
      </div>
    </div>
  {/if}
</section>

<style>
  .profile { display: flex; flex-direction: column; gap: 8px; flex: 1; min-height: 0; overflow: auto; }
  .head { display: flex; align-items: baseline; gap: 12px; flex-wrap: wrap; font-size: 12px; }
  h2 { margin: 0; font-size: 15px; }
  h3 { margin: 0 0 6px; font-size: 13px; }
  .spacer { flex: 1; }
  .spin { display: inline-block; animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .small { font-size: 11px; font-weight: normal; }
  .tiles { display: flex; gap: 8px; flex-wrap: wrap; }
  .tile {
    display: flex; flex-direction: column; align-items: flex-start; gap: 2px; min-width: 110px; padding: 6px 12px;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); text-align: left; font-size: 12px;
  }
  .tile strong { font-size: 18px; font-variant-numeric: tabular-nums; }
  button.tile:hover { border-color: var(--accent); }
  .tile.bad strong { color: var(--danger); }
  .tile.action strong { font-size: 13px; color: var(--accent); }
  .card { background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); padding: 8px 10px; min-width: 0; overflow-x: auto; }
  .chart-empty { height: 60px; display: grid; place-items: center; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(380px, 1fr)); gap: 8px; }
  table { border-collapse: collapse; width: 100%; font-size: 12px; }
  th, td { padding: 3px 8px; border-bottom: 1px solid var(--border); text-align: left; white-space: nowrap; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .link { border: none; background: transparent; padding: 0; color: var(--accent); font: inherit; text-align: left; }
  .link.err { color: var(--danger); }
  .link:hover { text-decoration: underline; }
  .err { color: var(--danger); }
  .actions { text-align: right; }
  .actions button { font-size: 11px; padding: 1px 6px; }
  .empty { padding: 24px; text-align: center; }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
