import { describe, expect, it } from 'vitest';
import type { ConfigSummary, SavedQuery } from './types';
import {
  adHocStep,
  current,
  decodeTrail,
  encodeTrail,
  newTrail,
  openTimeline,
  requestSetStep,
  setStepView,
  stepFromSaved,
  stepRange,
  timelineEligible,
  widenStep,
  withRange,
  TIMELINE_LIMIT,
  WIDE_WINDOW_MS,
} from './trail';

const cfg = {
  sources: [],
  canonicalFields: { request_id: { type: 'string', paths: { gateway: 'requestId' } } },
  requestIdField: 'request_id',
} as unknown as ConfigSummary;

const ctx = { env: 'production', apps: [], range: { kind: 'relative' as const, ms: 3600000 } };
const at = Date.parse('2026-12-16T10:00:00Z');
const MIN = 60_000;
const HOUR = 60 * MIN;

const timelineQuery: SavedQuery = {
  id: 'request-timeline',
  name: 'Request timeline',
  view: 'timeline',
  query: 'filter {{request}}\n| fields @timestamp, @message, @log\n| sort @timestamp asc',
  params: [{ name: 'request', field: 'request_id', required: true }],
};

describe('openTimeline', () => {
  const t = openTimeline(newTrail(ctx, adHocStep()), cfg, '01ABC', at);
  const s = current(t);

  it('adds a step filtered to the Request, in timeline view', () => {
    expect(t.steps).toHaveLength(2);
    expect(s.filters).toEqual([{ field: 'request_id', op: 'eq', values: ['01ABC'] }]);
    expect(s.view).toBe('timeline');
    expect(s.limit).toBe(TIMELINE_LIMIT);
    expect(s.text).toContain('@log');
    expect(s.text).toContain('sort @timestamp asc');
  });

  it('anchors its own window from 5 minutes before to 6 hours after the entry', () => {
    expect(s.range).toEqual({ kind: 'absolute', start: at - 5 * MIN, end: at + 6 * HOUR });
    expect(stepRange(t)).toEqual(s.range);
  });

  it('survives a round trip through the URL', () => {
    expect(decodeTrail(encodeTrail(t))).toEqual(t);
  });
});

describe('stepRange', () => {
  it('falls back to the Trail Context', () => {
    expect(stepRange(newTrail(ctx, adHocStep()))).toEqual(ctx.range);
  });
});

describe('widenStep', () => {
  it('widens the step window to 24 hours from its start', () => {
    const t = widenStep(openTimeline(newTrail(ctx, adHocStep()), cfg, 'R', at));
    expect(current(t).range).toEqual({ kind: 'absolute', start: at - 5 * MIN, end: at - 5 * MIN + WIDE_WINDOW_MS });
    expect(t.steps).toHaveLength(2);
  });
  it('leaves a step without its own window alone', () => {
    const t = newTrail(ctx, adHocStep());
    expect(widenStep(t)).toBe(t);
  });
});

describe('setStepView', () => {
  it('changes view settings in place, without a new step', () => {
    const t = setStepView(openTimeline(newTrail(ctx, adHocStep()), cfg, 'R', at), { view: 'table', sort: 'jobs', align: 'absolute', minLevel: 400 });
    expect(t.steps).toHaveLength(2);
    expect(current(t)).toMatchObject({ view: 'table', sort: 'jobs', align: 'absolute', minLevel: 400 });
  });
});

describe('timelineEligible', () => {
  it('accepts a step on one Request, by filter or by param', () => {
    expect(timelineEligible(current(openTimeline(newTrail(ctx, adHocStep()), cfg, 'R', at)), cfg)).toBe(true);
    expect(timelineEligible(stepFromSaved(timelineQuery, { request: 'R' }), cfg)).toBe(true);
  });
  it('accepts a Request Set step', () => {
    const t = requestSetStep(newTrail(ctx, adHocStep()), cfg, timelineQuery, ['a', 'b'], { count: 2, total: 2, saturated: false }, 'x');
    expect(timelineEligible(current(t), cfg)).toBe(true);
  });
  it('rejects other steps', () => {
    expect(timelineEligible(adHocStep(), cfg)).toBe(false);
    expect(timelineEligible(stepFromSaved(timelineQuery, { request: '' }), cfg)).toBe(false);
  });
});

describe('Saved Queries with view: timeline', () => {
  it('open in timeline view with the full row limit', () => {
    expect(stepFromSaved(timelineQuery)).toMatchObject({ view: 'timeline', limit: TIMELINE_LIMIT });
    expect(stepFromSaved({ ...timelineQuery, view: undefined }).view).toBeUndefined();
  });

  it('give a Request Set their own window, extended for Jobs', () => {
    const set = { start: at - HOUR, end: at };
    const t = requestSetStep(newTrail(ctx, adHocStep()), cfg, timelineQuery, ['a'], { count: 1, total: 1, saturated: false }, 'x', set);
    expect(current(t).range).toEqual({ kind: 'absolute', start: at - HOUR, end: at + 6 * HOUR });
  });
});

describe('decodeTrail rejects bad view settings', () => {
  const base = openTimeline(newTrail(ctx, adHocStep()), cfg, 'R', at);
  const withStep = (patch: Record<string, unknown>) => encodeTrail({ ...base, steps: [{ ...current(base), ...patch }] } as typeof base);
  it.each([
    ['view', { view: 'chart' }],
    ['align', { align: 'sideways' }],
    ['sort', { sort: 'random' }],
    ['minLevel', { minLevel: 'loud' }],
    ['unknown minLevel', { minLevel: 7 }],
    ['range', { range: { kind: 'absolute', start: 5, end: 1 } }],
  ])('%s', (_name, patch) => {
    expect(decodeTrail(withStep(patch))).toBeNull();
  });
});

describe('withRange', () => {
  it('changes the step window when the step has its own', () => {
    const t = withRange(openTimeline(newTrail(ctx, adHocStep()), cfg, 'R', at), { kind: 'relative', ms: HOUR });
    expect(current(t).range).toEqual({ kind: 'relative', ms: HOUR });
    expect(t.ctx).toEqual(ctx);
  });
  it('changes the shared Context otherwise', () => {
    const t = withRange(newTrail(ctx, adHocStep()), { kind: 'relative', ms: 2 * HOUR });
    expect(t.ctx.range).toEqual({ kind: 'relative', ms: 2 * HOUR });
  });
});
