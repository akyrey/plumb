import { describe, expect, it } from 'vitest';
import type { ConfigSummary } from './types';
import { prepare } from './results';
import { buildTimeline, incompleteRequests, levelRank, matches, sortRequests, visibleTicks, LEVEL_ERROR } from './timeline';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', label: 'Access', match: { prefix: { logger: 'http.log.access' } } },
    { name: 'usage', label: 'Usage', match: { equals: { type: 'api_usage' } } },
    { name: 'application', label: 'Application', match: { present: ['level_name'] } },
  ],
  canonicalFields: {
    request_id: { type: 'string', paths: { access: 'resp_headers.X-Request-Id.0', usage: 'requestId', application: 'extra.request_id' } },
    status: { type: 'int', paths: { access: 'status', usage: 'status' } },
    execution_context: { type: 'enum', values: ['WEB', 'TASK'], paths: { application: 'extra.kind' } },
  },
  guardrails: { defaultRangeMs: 3600000, confirmRangeOverMs: 604800000, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
  timeline: {
    request: { source: 'access', duration: { path: 'duration', unit: 's' } },
    jobs: {
      id: 'context.job_uuid',
      name: 'context.job',
      start: { equals: { message: 'job.processing' } },
      end: { equals: { message: 'job.processed' } },
      failed: { equals: { message: 'job.failed' } },
    },
  },
};

const T0 = Date.parse('2026-12-16T10:00:00Z');
const ts = (ms: number) => new Date(T0 + ms).toISOString().replace('T', ' ').slice(0, 23);
const appOf = (log: string) => log.split('/').pop() ?? '';

function row(at: number, source: string, entry: Record<string, unknown>, app = 'orders-api') {
  return { '@timestamp': ts(at), '@source': source, '@log': `123:/production/services/${app}`, '@message': JSON.stringify(entry) };
}
const access = (at: number, id: string, seconds: number, status = 200) => row(at, 'access', { logger: 'http.log.access.log0', level: 'info', duration: seconds, status, resp_headers: { 'X-Request-Id': [id] } });
const usage = (at: number, id: string) => row(at, 'usage', { type: 'api_usage', requestId: id, status: 200 });
const web = (at: number, id: string, message = 'hello', level = 'DEBUG') => row(at, 'application', { level_name: level, message, extra: { request_id: id, kind: 'WEB' } });
const task = (at: number, id: string, message: string, ctx: Record<string, unknown> = {}, level = 'INFO') =>
  row(at, 'application', { level_name: level, message, context: ctx, extra: { request_id: id, kind: 'TASK' } });
const job = (uuid: string, name = 'SyncOrder') => ({ job_uuid: uuid, job: name });

const build = (rows: Record<string, string>[], opts: { windowEnd?: number } = {}) => buildTimeline(prepare(rows), cfg, { appOf, ...opts });

describe('matches', () => {
  it('follows the Log Source match rules', () => {
    expect(matches({ a: { b: 1 } }, { equals: { 'a.b': '1' } })).toBe(true);
    expect(matches({ logger: 'http.log.access.x' }, { prefix: { logger: 'http.log.access' } })).toBe(true);
    expect(matches({ a: null }, { present: ['a'] })).toBe(false);
    expect(matches({ a: 'x' }, { equals: { a: 'x' }, present: ['b'] })).toBe(false);
  });
});

describe('levelRank', () => {
  it('reads Monolog level names, plain levels and HTTP 5xx', () => {
    expect(levelRank({ level_name: 'ERROR' }, '')).toBe(LEVEL_ERROR);
    expect(levelRank({ level_name: 'DEBUG' }, '')).toBeLessThan(levelRank({ level: 'info' }, ''));
    expect(levelRank({ level: 'info' }, '503')).toBe(LEVEL_ERROR);
    expect(levelRank({}, '')).toBe(levelRank({ level: 'info' }, ''));
  });
});

describe('buildTimeline: one Request', () => {
  const id = 'R1';
  const rows = [
    web(0, id, 'received'),
    usage(301, id),
    access(300, id, 0.3),
    task(1000, id, 'job.processing', job('J1')),
    task(1500, id, 'payload.built', job('J1'), 'DEBUG'),
    task(2000, id, 'job.processed', job('J1')),
  ];

  it('draws the HTTP bar from the access duration', () => {
    const [r] = build(rows).requests;
    expect(r.id).toBe(id);
    expect(r.http).toEqual([{ app: 'orders-api', start: T0, end: T0 + 300, exact: true }]);
  });

  it('builds a Job from its lifecycle lines and attributes its lines by id', () => {
    const [r] = build(rows).requests;
    expect(r.jobs).toHaveLength(1);
    expect(r.jobs[0]).toMatchObject({ id: 'J1', name: 'SyncOrder', app: 'orders-api' });
    expect(r.jobs[0].attempts).toEqual([{ start: T0 + 1000, end: T0 + 2000, status: 'ok', openStart: false, openEnd: false }]);
    const laneOf = (msg: string) => r.ticks.find((t) => t.message === msg)?.lane;
    expect(laneOf('payload.built')).toBe('orders-api|job:J1');
    expect(laneOf('received')).toBe('orders-api|web:application');
    expect(r.lanes.map((l) => l.label)).toEqual(['Access', 'Usage', 'Application WEB', 'SyncOrder']);
  });

  it('spans from the first entry to the end of the last Job', () => {
    const [r] = build(rows).requests;
    expect([r.start, r.end]).toEqual([T0, T0 + 2000]);
  });

  it('infers a dashed HTTP bar from the WEB entries when there is no access entry', () => {
    const [r] = build([web(0, id), web(120, id)]).requests;
    expect(r.http).toEqual([{ app: 'orders-api', start: T0, end: T0 + 120, exact: false }]);
  });

  it.each([
    ['missing', undefined],
    ['empty', ''],
    ['negative', -1],
  ])('ignores a %s access duration', (_name, duration) => {
    const line = row(150, 'access', { logger: 'http.log.access.log0', duration, resp_headers: { 'X-Request-Id': [id] } });
    const [r] = build([web(0, id), line, web(120, id)]).requests;
    expect(r.http).toEqual([{ app: 'orders-api', start: T0, end: T0 + 120, exact: false }]);
  });
});

describe('buildTimeline: Job attempts', () => {
  const id = 'R1';
  it('puts retries of the same Job id on one Job, failed attempts first', () => {
    const [r] = build([
      access(100, id, 0.1),
      task(500, id, 'job.processing', job('J1')),
      task(900, id, 'job.failed', job('J1'), 'ERROR'),
      task(10900, id, 'job.processing', job('J1')),
      task(11500, id, 'job.processed', job('J1')),
    ]).requests;
    expect(r.jobs[0].attempts.map((a) => a.status)).toEqual(['failed', 'ok']);
  });

  it('leaves a Job with no finish open, up to its last line', () => {
    const [r] = build([task(500, id, 'job.processing', job('J1')), task(800, id, 'step', job('J1'))], { windowEnd: T0 + 99999 }).requests;
    expect(r.jobs[0].attempts).toEqual([{ start: T0 + 500, end: T0 + 800, status: 'open', openStart: false, openEnd: true }]);
  });

  it('runs a Job with only a start to the end of the window', () => {
    const [r] = build([task(500, id, 'job.processing', job('J1'))], { windowEnd: T0 + 5000 }).requests;
    expect(r.jobs[0].attempts[0]).toMatchObject({ end: T0 + 5000, openEnd: true });
  });

  it('opens a Job on the left when its start is outside the window', () => {
    const [r] = build([task(500, id, 'step', job('J1')), task(900, id, 'job.processed', job('J1'))]).requests;
    expect(r.jobs[0].attempts).toEqual([{ start: T0 + 500, end: T0 + 900, status: 'ok', openStart: true, openEnd: false }]);
  });

  it('starts a retry whose start line is missing after the previous attempt', () => {
    const [r] = build([
      task(500, id, 'job.processing', job('J1')),
      task(900, id, 'job.failed', job('J1'), 'ERROR'),
      task(5000, id, 'step', job('J1')),
      task(6000, id, 'job.processed', job('J1')),
    ]).requests;
    expect(r.jobs[0].attempts[1]).toEqual({ start: T0 + 5000, end: T0 + 6000, status: 'ok', openStart: true, openEnd: false });
  });
});

describe('buildTimeline: attribution of TASK lines', () => {
  const id = 'R1';
  const twoJobs = [
    task(1000, id, 'job.processing', job('A', 'First')),
    task(2000, id, 'job.processed', job('A', 'First')),
    task(1500, id, 'job.processing', job('B', 'Second')),
    task(3000, id, 'job.processed', job('B', 'Second')),
  ];
  it('matches a line without a Job id by time when only one Job could fit', () => {
    const [r] = build([...twoJobs, task(2500, id, 'lonely')]).requests;
    expect(r.ticks.find((t) => t.message === 'lonely')?.lane).toBe('orders-api|job:B');
  });
  it('puts a line two Jobs could have written in the unattributed lane', () => {
    const [r] = build([...twoJobs, task(1700, id, 'ambiguous')]).requests;
    expect(r.ticks.find((t) => t.message === 'ambiguous')?.lane).toBe('orders-api|task');
    expect(r.lanes.at(-1)?.label).toBe('TASK (unattributed)');
  });
  it('orders Job lanes by start time', () => {
    const [r] = build(twoJobs).requests;
    expect(r.lanes.map((l) => l.label)).toEqual(['First', 'Second']);
  });
});

describe('buildTimeline: Apps and Request Sets', () => {
  it('groups by App only when the Request spans several', () => {
    const [r] = build([access(300, 'R1', 0.3), row(100, 'application', { level_name: 'INFO', message: 'paid', extra: { request_id: 'R1', kind: 'WEB' } }, 'payments-api')]).requests;
    expect(r.apps).toEqual(['orders-api', 'payments-api']);
    expect(r.lanes.map((l) => l.label)).toEqual(['orders-api · Access', 'payments-api · Application WEB']);
  });

  it('builds one Request per id, in order of first entry', () => {
    const tl = build([access(500, 'B', 0.1), access(100, 'A', 0.1)]);
    expect(tl.requests.map((r) => r.id)).toEqual(['A', 'B']);
    expect([tl.start, tl.end]).toEqual([T0, T0 + 500]);
  });

  it('skips rows that are not entries of a Request', () => {
    expect(build([{ count: '3' }, row(0, 'application', { level_name: 'INFO', message: 'x' })]).requests).toEqual([]);
  });
});

describe('sortRequests', () => {
  const tl = build([
    access(100, 'fast', 0.1),
    access(2000, 'slow', 1.5),
    web(2100, 'err', 'boom', 'ERROR'),
    task(3000, 'jobby', 'job.processing', job('J')),
    task(3100, 'jobby', 'job.processed', job('J')),
  ]);
  const ids = (key: Parameters<typeof sortRequests>[1]) => sortRequests(tl.requests, key).map((r) => r.id);

  it('sorts by total duration, longest first', () => {
    expect(ids('total')[0]).toBe('slow');
  });
  it('sorts by start, HTTP duration, Job count and errors first', () => {
    expect(ids('start')).toEqual(['fast', 'slow', 'err', 'jobby']);
    expect(ids('http')[0]).toBe('slow');
    expect(ids('jobs')[0]).toBe('jobby');
    expect(ids('errors')[0]).toBe('err');
  });
  it('does not change the input', () => {
    const before = tl.requests.map((r) => r.id);
    sortRequests(tl.requests, 'total');
    expect(tl.requests.map((r) => r.id)).toEqual(before);
  });
});

describe('visibleTicks', () => {
  it('hides ticks below the minimum level', () => {
    const [r] = build([web(0, 'R', 'dbg', 'DEBUG'), web(1, 'R', 'err', 'ERROR')]).requests;
    expect(visibleTicks(r, LEVEL_ERROR).map((t) => t.message)).toEqual(['err']);
    expect(visibleTicks(r, 0)).toHaveLength(2);
  });
});

describe('incompleteRequests', () => {
  it('flags nothing when the row limit was not reached', () => {
    const tl = build([access(0, 'A', 0.1)]);
    expect(incompleteRequests(tl, 1, 10).size).toBe(0);
  });
  it('flags Requests that may continue past the cut, and open Jobs', () => {
    const hour = 3600_000;
    const tl = build([access(0, 'early', 0.1), task(1000, 'open', 'job.processing', job('J')), access(7 * hour, 'late', 0.1)]);
    expect([...incompleteRequests(tl, 3, 3)].sort()).toEqual(['late', 'open']);
  });
});
