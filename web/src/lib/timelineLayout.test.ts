import { describe, expect, it } from 'vitest';
import type { Attempt, Timeline, TimelineRequest } from './timeline';
import { axisTicks, formatClock, formatOffset, hitTest, layoutTimeline, packTracks, rowHttp, type Geometry } from './timelineLayout';

const attempt = (start: number, end: number, status: Attempt['status'] = 'ok'): Attempt => ({ start, end, status, openStart: false, openEnd: false });

function req(id: string, start: number, end: number, extra: Partial<TimelineRequest> = {}): TimelineRequest {
  return {
    id,
    apps: ['a'],
    start,
    end,
    firstEntry: start,
    lastEntry: end,
    http: [{ app: 'a', start, end: start + 100, exact: true }],
    jobs: [],
    ticks: [{ t: start, row: 0, source: 'access', app: 'a', level: 200, message: 'm', lane: 'a|src:access' }],
    lanes: [{ key: 'a|src:access', label: 'Access', app: 'a', kind: 'source' }],
    errors: 0,
    ...extra,
  };
}
const tl = (...requests: TimelineRequest[]): Timeline => ({ requests, start: Math.min(...requests.map((r) => r.start)), end: Math.max(...requests.map((r) => r.end)) });

describe('packTracks', () => {
  it('puts Jobs on one track unless they overlap', () => {
    expect(packTracks([[attempt(0, 10)], [attempt(20, 30)], [attempt(5, 25)]])).toEqual([0, 0, 1]);
  });
});

describe('layoutTimeline', () => {
  const geometry: Geometry = { width: 1000, gutter: 200 };

  it('stacks one row per Request in the given order, taller when Jobs overlap', () => {
    const jobs = [
      { id: 'j1', name: 'J1', app: 'a', attempts: [attempt(1000, 3000)] },
      { id: 'j2', name: 'J2', app: 'a', attempts: [attempt(2000, 4000)] },
    ];
    const l = layoutTimeline(tl(req('A', 0, 500), req('B', 1000, 4000, { jobs })), { order: ['B', 'A'], align: 'aligned', geometry });
    expect(l.mode).toBe('stacked');
    expect(l.rows.map((r) => r.requestId)).toEqual(['B', 'A']);
    expect(l.rows[0].height).toBeGreaterThan(l.rows[1].height);
    expect(l.rows[1].y).toBe(l.rows[0].y + l.rows[0].height);
    expect(l.height).toBe(l.rows[1].y + l.rows[1].height);
  });

  it('aligns Requests on their own start, or uses wall-clock time', () => {
    const t = tl(req('A', 0, 500), req('B', 1000, 4000));
    const aligned = layoutTimeline(t, { order: ['A', 'B'], align: 'aligned', geometry });
    expect([aligned.domain.start, aligned.domain.end]).toEqual([0, 3000]);
    expect(aligned.rows[1].origin).toBe(1000);
    const absolute = layoutTimeline(t, { order: ['A', 'B'], align: 'absolute', geometry });
    expect([absolute.domain.start, absolute.domain.end]).toEqual([0, 4000]);
    expect(absolute.rows[1].origin).toBe(0);
  });

  it('expands a single Request into its lanes, in absolute time', () => {
    const lanes = [
      { key: 'a|src:access', label: 'Access', app: 'a', kind: 'source' as const },
      { key: 'a|web:application', label: 'Application WEB', app: 'a', kind: 'web' as const },
    ];
    const l = layoutTimeline(tl(req('A', 100, 600, { lanes })), { order: ['A'], align: 'aligned', geometry });
    expect(l.mode).toBe('single');
    expect(l.rows.map((r) => r.label)).toEqual(['Access', 'Application WEB']);
    expect(l.rows.map((r) => r.lane)).toEqual(['a|src:access', 'a|web:application']);
    expect([l.domain.start, l.domain.end]).toEqual([100, 600]);
  });

  it('maps time to x between the gutter and the right edge', () => {
    const l = layoutTimeline(tl(req('A', 0, 1000)), { order: ['A'], align: 'absolute', geometry });
    expect(l.x(0)).toBe(206);
    expect(l.x(1000)).toBeCloseTo(1000 - 8);
  });
});

describe('hitTest', () => {
  const geometry: Geometry = { width: 1000, gutter: 200 };
  const jobs = [{ id: 'j', name: 'J', app: 'a', attempts: [attempt(300, 900, 'failed')] }];
  const one = tl(req('A', 0, 1000, { jobs }), req('B', 0, 1000));

  it('finds the Request label in the gutter', () => {
    const l = layoutTimeline(one, { order: ['A', 'B'], align: 'absolute', geometry });
    expect(hitTest(l, one, 50, l.rows[1].y + 2, 0)).toEqual({ kind: 'label', requestId: 'B' });
  });

  it('finds the nearest tick within a few pixels before bars', () => {
    const l = layoutTimeline(one, { order: ['A', 'B'], align: 'absolute', geometry });
    const hit = hitTest(l, one, l.x(0) + 2, l.rows[0].y + 3, 0);
    expect(hit).toMatchObject({ kind: 'tick', requestId: 'A' });
  });

  it('finds a Job attempt under the pointer', () => {
    const l = layoutTimeline(one, { order: ['A', 'B'], align: 'absolute', geometry });
    const track = l.rows[0].tracks.jobs[0];
    expect(hitTest(l, one, l.x(600), track.y + 2, 0)).toMatchObject({ kind: 'attempt', requestId: 'A', jobId: 'j', attempt: 0 });
  });

  it('picks a Job attempt over the ticks at its edges when stacked', () => {
    const edge = { t: 300, row: 1, source: 'application', app: 'a', level: 200, message: 'job.started', lane: 'a|job:j' };
    const withEdge = tl(req('A', 0, 1000, { jobs, ticks: [...req('A', 0, 1000).ticks, edge] }), req('B', 0, 1000));
    const l = layoutTimeline(withEdge, { order: ['A', 'B'], align: 'absolute', geometry });
    const track = l.rows[0].tracks.jobs[0];
    expect(hitTest(l, withEdge, l.x(300) + 1, track.y + 2, 0)).toMatchObject({ kind: 'attempt', jobId: 'j' });
  });

  it('ignores ticks hidden by the level filter', () => {
    const l = layoutTimeline(one, { order: ['A', 'B'], align: 'absolute', geometry });
    expect(hitTest(l, one, l.x(0) + 1, l.rows[0].y + 3, 400)?.kind).not.toBe('tick');
  });
});

describe('axisTicks', () => {
  it('picks round steps that fit the width', () => {
    const ticks = axisTicks(0, 10_000, 800);
    expect(ticks[0]).toBe(0);
    expect(ticks[1] - ticks[0]).toBe(1000);
    expect(axisTicks(0, 3 * 3600_000, 300).length).toBeLessThanOrEqual(6);
  });
});

describe('formatOffset', () => {
  it('reads like a duration', () => {
    expect(formatOffset(0)).toBe('0');
    expect(formatOffset(250)).toBe('+250ms');
    expect(formatOffset(1500)).toBe('+1.5s');
    expect(formatOffset(90_000)).toBe('+1m30s');
    expect(formatOffset(2 * 3600_000 + 60_000)).toBe('+2h1m');
  });
});

describe('rowHttp', () => {
  const exact = { app: 'a', start: 0, end: 1, exact: true };
  const inferred = { app: 'b', start: 0, end: 1, exact: false };
  const lane = (key: string) => ({ key, label: '', app: key.split('|')[0], kind: 'source' as const });
  const row = (key: string) => ({ key, label: '', requestId: 'A', lane: key, y: 0, height: 20, origin: 0, tracks: { ticks: { y: 0, h: 0 }, http: { y: 0, h: 0 }, jobs: [] } });

  it('draws an exact span in its source lane and an inferred one in the first WEB lane only', () => {
    const r = req('A', 0, 1, { http: [exact, inferred], lanes: ['a|src:access', 'a|src:gateway', 'b|web:application', 'b|web:gateway'].map(lane) });
    expect(rowHttp(r, row('a|src:access'), 'access')).toEqual([exact]);
    expect(rowHttp(r, row('b|web:application'), 'access')).toEqual([inferred]);
    expect(rowHttp(r, row('b|web:gateway'), 'access')).toEqual([]);
    expect(rowHttp(r, row('a|src:gateway'), 'access')).toEqual([]);
  });

  it('draws an exact span in the WEB lane when its source carries an execution context', () => {
    const r = req('A', 0, 1, { http: [exact], lanes: ['a|web:access'].map(lane) });
    expect(rowHttp(r, row('a|web:access'), 'access')).toEqual([exact]);
  });
});

describe('formatClock', () => {
  const t = Date.parse('2026-12-16T10:20:30.456Z');
  it('adds the date over a day and milliseconds under ten seconds', () => {
    expect(formatClock(t, 3 * 24 * 3600_000)).toBe('12-16 10:20');
    expect(formatClock(t, 3600_000)).toBe('10:20');
    expect(formatClock(t, 60_000)).toBe('10:20:30');
    expect(formatClock(t, 500)).toBe('10:20:30.456');
  });
});
