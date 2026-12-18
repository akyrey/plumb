import { describe, expect, it } from 'vitest';
import type { Row, TimelineConfig } from './types';
import { buildJobRuns, filterRuns, filterStats, formatDuration, jobNameStats, percentile, sortRuns, sortStats, type JobRun } from './jobs';

type JobsConfig = NonNullable<TimelineConfig['jobs']>;

const jobs: JobsConfig = {
  id: 'context.job_uuid',
  name: 'context.job',
  start: { equals: { message: 'job.processing' } },
  end: { equals: { message: 'job.processed' } },
  failed: { equals: { message: 'job.failed' } },
  stuckAfterMs: 15 * 60_000,
};

const T0 = Date.parse('2026-12-16T10:00:00Z');
const MIN = 60_000;
const ts = (ms: number) => new Date(T0 + ms).toISOString().replace('T', ' ').slice(0, 23);

/** A projected lifecycle line, as the jobs query returns it (newest first). */
function line(at: number, id: string, message: string, name = 'Sync', request = `req-${id}`): Row {
  return { '@timestamp': ts(at), '@log': '123:/production/services/orders-api', plumb_job_id: id, plumb_job_name: name, plumb_request_id: request, message };
}

const opts = { windowEnd: T0 + 60 * MIN, stuckAfterMs: jobs.stuckAfterMs! };

function byId(runs: JobRun[]): Record<string, JobRun> {
  return Object.fromEntries(runs.map((r) => [r.id, r]));
}

describe('buildJobRuns', () => {
  const rows = [
    // ok on the first attempt, 2s
    line(0, 'a', 'job.processing'),
    line(2000, 'a', 'job.processed'),
    // failed, retried, then ok
    line(MIN, 'b', 'job.processing'),
    line(MIN + 1000, 'b', 'job.failed'),
    line(MIN + 11_000, 'b', 'job.processing'),
    line(MIN + 14_000, 'b', 'job.processed'),
    // failed on every attempt
    line(2 * MIN, 'c', 'job.processing', 'Mail'),
    line(2 * MIN + 500, 'c', 'job.failed', 'Mail'),
    line(2 * MIN + 10_500, 'c', 'job.processing', 'Mail'),
    line(2 * MIN + 11_000, 'c', 'job.failed', 'Mail'),
    // started 40 minutes before the window ends, never finished: stuck
    line(20 * MIN, 'd', 'job.processing'),
    // started 5 minutes before the window ends: still running
    line(55 * MIN, 'e', 'job.processing', 'Mail'),
    // a finish whose start was before the window
    line(3 * MIN, 'f', 'job.processed'),
    // not a lifecycle line of a known role, and a line with no id: ignored
    { ...line(4 * MIN, 'g', 'warehouse.payload.built') },
    { '@timestamp': ts(5 * MIN), message: 'job.processing' },
  ].reverse();
  const runs = buildJobRuns(rows, jobs, opts);
  const r = byId(runs);

  it('pairs each Job id into attempts and gives it a status', () => {
    expect(Object.keys(r).sort()).toEqual(['a', 'b', 'c', 'd', 'e', 'f']);
    expect(r.a).toMatchObject({ name: 'Sync', requestId: 'req-a', status: 'ok', start: T0, duration: 2000 });
    expect(r.a.attempts).toHaveLength(1);
    expect(r.b.attempts.map((a) => a.status)).toEqual(['failed', 'ok']);
    expect(r.b).toMatchObject({ status: 'ok', failures: 1, duration: 14_000 });
    expect(r.c).toMatchObject({ status: 'failed', failures: 2, name: 'Mail' });
  });

  it('calls a Job stuck when its last attempt has no finish and started stuckAfter before the window end', () => {
    expect(r.d.status).toBe('stuck');
    expect(r.d.duration).toBeNull();
    expect(r.e.status).toBe('running');
  });

  it('keeps a Job whose start was not seen, with no duration', () => {
    expect(r.f.status).toBe('ok');
    expect(r.f.attempts[0].openStart).toBe(true);
    expect(r.f.duration).toBeNull();
  });

  it('lists Jobs newest first', () => {
    expect(runs.map((x) => x.id)).toEqual(['e', 'd', 'f', 'c', 'b', 'a']);
  });

  it('names a Job by its id when the name is missing', () => {
    const [only] = buildJobRuns([{ ...line(0, 'x', 'job.processing'), plumb_job_name: '' }], jobs, opts);
    expect(only.name).toBe('x');
  });
});

describe('jobNameStats', () => {
  const rows = [
    line(0, 'a', 'job.processing'),
    line(1000, 'a', 'job.processed'),
    line(MIN, 'b', 'job.processing'),
    line(MIN + 1000, 'b', 'job.failed'),
    line(MIN + 2000, 'b', 'job.processing'),
    line(MIN + 5000, 'b', 'job.processed'),
    line(20 * MIN, 'd', 'job.processing'),
    line(0, 'm', 'job.processing', 'Mail'),
    line(10_000, 'm', 'job.processed', 'Mail'),
  ].reverse();
  const stats = jobNameStats(buildJobRuns(rows, jobs, opts));
  const sync = stats.find((s) => s.name === 'Sync')!;

  it('counts runs, attempts, failures, retries and stuck Jobs per name', () => {
    expect(stats.map((s) => s.name)).toEqual(['Mail', 'Sync']);
    expect(sync).toMatchObject({ runs: 3, attempts: 4, failures: 1, retries: 1, stuck: 1 });
    expect(sync.failureRate).toBeCloseTo(0.25);
  });

  it('takes duration percentiles over attempts with both ends seen', () => {
    // attempts: 1000 (a), 1000 (b failed), 3000 (b ok); d is open
    expect(sync).toMatchObject({ p50: 1000, p95: 3000, max: 3000 });
  });
});

describe('percentile', () => {
  it('uses the nearest rank', () => {
    const xs = Array.from({ length: 100 }, (_, i) => i + 1);
    expect(percentile(xs, 50)).toBe(50);
    expect(percentile(xs, 95)).toBe(95);
    expect(percentile([7], 95)).toBe(7);
    expect(percentile([], 50)).toBeNull();
  });
});

describe('sorting and filtering', () => {
  const runs = buildJobRuns(
    [
      line(0, 'a', 'job.processing'),
      line(1000, 'a', 'job.processed'),
      line(MIN, 'c', 'job.processing', 'Mail'),
      line(MIN + 500, 'c', 'job.failed', 'Mail'),
      line(10 * MIN, 'd', 'job.processing', 'Report'),
    ].reverse(),
    jobs,
    opts,
  );
  const stats = jobNameStats(runs);

  it('sorts names by any column, ties by name, and empty durations last', () => {
    expect(sortStats(stats, { key: 'failures', desc: true }).map((s) => s.name)).toEqual(['Mail', 'Report', 'Sync']);
    expect(sortStats(stats, { key: 'name', desc: true }).map((s) => s.name)).toEqual(['Sync', 'Report', 'Mail']);
    expect(sortStats(stats, { key: 'p95', desc: false }).map((s) => s.name)).toEqual(['Mail', 'Sync', 'Report']);
    expect(sortStats(stats, { key: 'p95', desc: true }).map((s) => s.name)).toEqual(['Sync', 'Mail', 'Report']);
  });

  it('sorts Jobs by any column', () => {
    expect(sortRuns(runs, { key: 'start', desc: false }).map((r) => r.id)).toEqual(['a', 'c', 'd']);
    expect(sortRuns(runs, { key: 'status', desc: false }).map((r) => r.status)).toEqual(['failed', 'ok', 'stuck']);
  });

  it('keeps only stuck or failed Jobs and names', () => {
    expect(filterRuns(runs, 'stuck').map((r) => r.id)).toEqual(['d']);
    expect(filterRuns(runs, 'failed').map((r) => r.id)).toEqual(['c']);
    expect(filterRuns(runs, undefined)).toHaveLength(3);
    expect(filterStats(stats, 'stuck').map((s) => s.name)).toEqual(['Report']);
    expect(filterStats(stats, 'failed').map((s) => s.name)).toEqual(['Mail']);
  });
});

describe('formatDuration', () => {
  it('reads at a glance', () => {
    expect(formatDuration(null)).toBe('–');
    expect(formatDuration(850)).toBe('850 ms');
    expect(formatDuration(2400)).toBe('2.4 s');
    expect(formatDuration(200_000)).toBe('3m 20s');
    expect(formatDuration(7_500_000)).toBe('2h 5m');
  });
});
