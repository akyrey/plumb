<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { formatCount } from '../lib/results';
  import { formatTime } from '../lib/time';
  import type { Step } from '../lib/trail';
  import type { Row } from '../lib/types';
  import {
    buildJobRuns,
    filterRuns,
    filterStats,
    formatDuration,
    jobNameStats,
    sortRuns,
    sortStats,
    DEFAULT_STUCK_AFTER_MS,
    type JobFilter,
    type JobRun,
    type JobSort,
    type NameSortKey,
    type RunSortKey,
  } from '../lib/jobs';

  interface Props {
    rows: Row[];
    step: Step;
    limit: number;
    /** End of the queried window (epoch ms). */
    windowEnd: number;
  }
  let { rows, step, limit, windowEnd }: Props = $props();

  const NAME_COLUMNS: { key: NameSortKey; label: string; title?: string }[] = [
    { key: 'name', label: 'Job' },
    { key: 'runs', label: 'Runs', title: 'Distinct Jobs (job ids)' },
    { key: 'attempts', label: 'Attempts' },
    { key: 'failures', label: 'Failures', title: 'Failed attempts' },
    { key: 'failureRate', label: 'Failure rate', title: 'Failed attempts over attempts' },
    { key: 'retries', label: 'Retries', title: 'Attempts after the first' },
    { key: 'p50', label: 'p50', title: 'Median attempt duration, start to finish' },
    { key: 'p95', label: 'p95' },
    { key: 'max', label: 'Max' },
    { key: 'stuck', label: 'Stuck' },
  ];
  const RUN_COLUMNS: { key: RunSortKey; label: string }[] = [
    { key: 'id', label: 'Job id' },
    { key: 'request', label: 'Request' },
    { key: 'attempts', label: 'Attempts' },
    { key: 'status', label: 'Status' },
    { key: 'duration', label: 'Duration' },
    { key: 'start', label: 'Started' },
  ];
  const FILTERS: { value: JobFilter | undefined; label: string }[] = [
    { value: undefined, label: 'All' },
    { value: 'stuck', label: 'Stuck only' },
    { value: 'failed', label: 'Failed only' },
  ];
  const TEXT_KEYS = new Set(['name', 'id', 'request', 'status']);

  const jobsCfg = $derived(session.cfg.timeline?.jobs);
  const stuckAfterMs = $derived(jobsCfg?.stuckAfterMs ?? DEFAULT_STUCK_AFTER_MS);
  const allRuns = $derived(jobsCfg ? buildJobRuns(rows, jobsCfg, { windowEnd, stuckAfterMs }) : []);
  const filter = $derived(step.jobFilter);
  const saturated = $derived(rows.length >= limit);

  const sort = $derived<JobSort>(step.jobSort ?? (step.jobName ? { key: 'start', desc: true } : { key: 'runs', desc: true }));
  const stats = $derived(sortStats(filterStats(jobNameStats(allRuns), filter), sort));
  const runs = $derived(sortRuns(filterRuns(allRuns.filter((r) => r.name === step.jobName), filter), sort));

  function sortBy(key: NameSortKey | RunSortKey) {
    const desc = sort.key === key ? !sort.desc : !TEXT_KEYS.has(key);
    session.setView({ jobSort: { key, desc } });
  }

  function arrow(key: string): string {
    return sort.key === key ? (sort.desc ? ' ▾' : ' ▴') : '';
  }

  function openRun(r: JobRun) {
    if (r.requestId) session.openTimeline(r.requestId, r.start);
  }

  const percent = (x: number) => `${(x * 100).toFixed(x > 0 && x < 0.1 ? 1 : 0)}%`;
</script>

<section class="jobs" data-testid="jobs-panel">
  {#if !jobsCfg}
    <div class="warn-box" data-testid="jobs-unconfigured">
      The Jobs view needs to know how Jobs are logged. Add a <code>timeline.jobs</code> section to plumb.yaml (<code>id</code>,
      <code>name</code>, and <code>start</code> / <code>end</code> / <code>failed</code> match conditions); see the README, <em>Request Timeline</em>.
    </div>
  {:else}
    <div class="head">
      <strong>{step.jobName ? step.jobName : 'Jobs'}</strong>
      <span class="muted">
        {#if step.jobName}{formatCount(runs.length)} Jobs{:else}{formatCount(allRuns.length)} Jobs · {formatCount(stats.length)} names{/if}
        · stuck after {formatDuration(stuckAfterMs)} with no finish
      </span>
      <span class="spacer"></span>
      <div class="seg" role="group" aria-label="Show">
        {#each FILTERS as f (f.label)}
          <button class:active={filter === f.value} aria-pressed={filter === f.value} onclick={() => session.setView({ jobFilter: f.value })}>{f.label}</button>
        {/each}
      </div>
    </div>
    {#if saturated}
      <div class="warn">
        The row limit was reached: the oldest Jobs in the range are missing or incomplete, so counts are lower bounds. Narrow the time range or the Apps.
      </div>
    {/if}

    <div class="scroll">
      {#if !step.jobName}
        <table data-testid="jobs-names">
          <thead>
            <tr>
              {#each NAME_COLUMNS as c (c.key)}
                <th class:num={!TEXT_KEYS.has(c.key)} title={c.title}><button class="ghost" onclick={() => sortBy(c.key)}>{c.label}{arrow(c.key)}</button></th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each stats as s (s.name)}
              <tr>
                <td><button class="ghost link" onclick={() => session.openJobName(s.name)} data-testid="job-name">{s.name}</button></td>
                <td class="num">{formatCount(s.runs)}</td>
                <td class="num">{formatCount(s.attempts)}</td>
                <td class="num" class:bad={s.failures > 0}>{formatCount(s.failures)}</td>
                <td class="num">{percent(s.failureRate)}</td>
                <td class="num">{formatCount(s.retries)}</td>
                <td class="num">{formatDuration(s.p50)}</td>
                <td class="num">{formatDuration(s.p95)}</td>
                <td class="num">{formatDuration(s.max)}</td>
                <td class="num" class:bad={s.stuck > 0} data-testid="job-stuck">{formatCount(s.stuck)}</td>
              </tr>
            {:else}
              <tr><td colspan={NAME_COLUMNS.length} class="muted empty">No Jobs {filter ? 'match this filter' : 'in this range'}.</td></tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <table data-testid="jobs-runs">
          <thead>
            <tr>
              {#each RUN_COLUMNS as c (c.key)}
                <th class:num={!TEXT_KEYS.has(c.key)}><button class="ghost" onclick={() => sortBy(c.key)}>{c.label}{arrow(c.key)}</button></th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each runs as r (r.id)}
              <tr>
                <td class="mono">
                  <button class="ghost link mono" disabled={!r.requestId} onclick={() => openRun(r)} data-testid="job-run"
                    title={r.requestId ? 'Open the Timeline of its Request' : 'No Request id on its lines'}>{r.id}</button>
                </td>
                <td class="mono">{r.requestId || '–'}</td>
                <td class="num">{r.attempts.length}</td>
                <td><span class="status {r.status}" data-testid="job-status">{r.status}</span></td>
                <td class="num">{formatDuration(r.duration)}</td>
                <td class="num">{formatTime(r.start)}</td>
              </tr>
            {:else}
              <tr><td colspan={RUN_COLUMNS.length} class="muted empty">No Jobs {filter ? 'match this filter' : 'of this name in this range'}.</td></tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </div>
  {/if}
</section>

<style>
  .jobs { display: flex; flex-direction: column; gap: 6px; flex: 1; min-height: 160px; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); padding: 8px; }
  .head { display: flex; align-items: center; gap: 8px; font-size: 12px; flex-wrap: wrap; }
  .spacer { flex: 1; }
  .warn { color: var(--warn); font-size: 12px; font-weight: 600; }
  .scroll { overflow: auto; flex: 1; }
  table { border-collapse: collapse; width: 100%; font-size: 12px; }
  th { position: sticky; top: 0; background: var(--panel); text-align: left; border-bottom: 1px solid var(--border); white-space: nowrap; }
  th button { padding: 4px 6px; font-weight: 600; width: 100%; text-align: inherit; }
  td { padding: 4px 6px; border-bottom: 1px solid var(--border); white-space: nowrap; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .link { padding: 0; color: var(--accent); text-align: left; }
  .bad { color: var(--danger, #dc2626); font-weight: 600; }
  tbody tr:hover { background: var(--accent-soft); }
  .link:disabled { color: inherit; cursor: default; }
  .status { padding: 1px 6px; border-radius: 999px; border: 1px solid var(--border); }
  .status.failed, .status.stuck { color: var(--danger, #dc2626); border-color: currentColor; }
  .status.running { color: var(--muted); }
  .empty { padding: 16px; text-align: center; }
  .seg { display: flex; }
  .seg button { border-radius: 0; margin-left: -1px; padding: 2px 8px; font-size: 12px; }
  .seg button:first-child { border-radius: var(--radius) 0 0 var(--radius); }
  .seg button:last-child { border-radius: 0 var(--radius) var(--radius) 0; }
  .seg button.active { background: var(--accent-soft); border-color: var(--accent); position: relative; }
</style>
