import { describe, expect, it } from 'vitest';
import type { ConfigSummary, SavedQuery } from './types';
import {
  addFilter,
  adHocStep,
  canonicalFor,
  closeStep,
  current,
  decodeTrail,
  encodeTrail,
  entriesPrefix,
  filterFor,
  goTo,
  groupBy,
  newTrail,
  removeFilter,
  requestSetStep,
  rowFilters,
  showEntries,
  stepFromSaved,
  followUp,
  trailFromHash,
  hashFor,
  withContext,
  setCompare,
  TRAIL_VERSION,
  hold,
  release,
  type Trail,
} from './trail';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: { prefix: { logger: 'http.log.access' } } },
    { name: 'gateway', match: { equals: { type: 'api_gateway' } } },
    { name: 'application', match: { present: ['level_name'] } },
  ],
  canonicalFields: {
    request_id: { type: 'string', paths: { access: 'resp_headers.X-Request-Id.0', gateway: 'requestId', application: 'ctx.request_id' } },
    account: { type: 'int', label: 'Account', paths: { gateway: 'accountId', application: 'ctx.account_id' } },
    http_method: { type: 'string', paths: { access: 'request.method', gateway: 'method' } },
    route: { type: 'string', paths: { gateway: 'route' } },
    endpoint: { type: 'string', composite: ['http_method', 'route'] },
  },
  guardrails: { defaultRangeMs: 3600000, confirmRangeOverMs: 604800000, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
};

const errorsByEndpoint: SavedQuery = {
  id: 'server-errors-by-endpoint',
  name: 'Server errors by endpoint',
  sources: ['gateway'],
  query: 'filter status >= 500\n| stats count(*) as errors by method, route\n| sort errors desc',
};

const ctx = { env: 'production', apps: [], range: { kind: 'relative' as const, ms: 3600000 } };

describe('hold', () => {
  const held = () => hold(addFilter(newTrail(ctx, stepFromSaved(errorsByEndpoint)), cfg, { field: 'account', op: 'eq', values: ['35'] }));

  it('makes every step wait for Run, through a link, and releases only the current one', () => {
    const t = decodeTrail(encodeTrail(held()))!;
    expect(t.steps.map((s) => s.held)).toEqual([true, true]);
    expect(release(t).steps.map((s) => s.held)).toEqual([true, undefined]);
  });

  it('leaves the views that decide on their own when to run', () => {
    expect(current(hold(newTrail(ctx, { ...adHocStep(), mode: 'board' }))).held).toBeUndefined();
  });

  it('runs a drill-down, but keeps waiting when a filter is only removed', () => {
    expect(current(groupBy(held(), cfg, 'route', false)).held).toBeUndefined();
    expect(current(removeFilter(held(), cfg, 0)).held).toBe(true);
    expect(current(removeFilter(release(held()), cfg, 0)).held).toBeUndefined();
  });

  it('refuses a link whose held flag is not a boolean', () => {
    const t = newTrail(ctx, adHocStep());
    expect(decodeTrail(encodeTrail({ ...t, steps: [{ ...t.steps[0], held: 'yes' as unknown as boolean }] }))).toBeNull();
  });
});

describe('closeStep', () => {
  const three = () => {
    let t = newTrail(ctx, adHocStep());
    t = addFilter(t, cfg, { field: 'account', op: 'eq', values: ['35'] });
    return addFilter(t, cfg, { field: 'route', op: 'eq', values: ['a'] });
  };

  it('moves back to the previous step when the current one is closed', () => {
    const t = three();
    const closed = closeStep(t, 2)!;
    expect(closed.steps).toHaveLength(2);
    expect(closed.cursor).toBe(1);
    expect(current(closed).id).toBe(t.steps[1].id);
  });

  it('keeps the cursor on the same step when an earlier one is closed', () => {
    const t = three();
    const closed = closeStep(t, 0)!;
    expect(closed.cursor).toBe(1);
    expect(current(closed).id).toBe(t.steps[2].id);
  });

  it('keeps the cursor when a step ahead of it is closed', () => {
    const t = goTo(three(), 0);
    const closed = closeStep(t, 2)!;
    expect(closed.cursor).toBe(0);
    expect(closed.steps.map((s) => s.id)).toEqual([t.steps[0].id, t.steps[1].id]);
  });

  it('stays on the first step when the first step is current and closed', () => {
    const t = goTo(three(), 0);
    const closed = closeStep(t, 0)!;
    expect(closed.cursor).toBe(0);
    expect(current(closed).id).toBe(t.steps[1].id);
  });

  it('returns null when closing the only step', () => {
    expect(closeStep(newTrail(ctx, adHocStep()), 0)).toBeNull();
  });

  it('ignores an index out of range', () => {
    const t = three();
    expect(closeStep(t, 7)).toBe(t);
  });
});

describe('trail navigation', () => {
  it('pushes steps after the cursor and drops the forward history', () => {
    let t = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    t = addFilter(t, cfg, { field: 'account', op: 'eq', values: ['35'] });
    t = addFilter(t, cfg, { field: 'route', op: 'eq', values: ['a'] });
    expect(t.steps).toHaveLength(3);
    t = goTo(t, 0);
    t = addFilter(t, cfg, { field: 'account', op: 'neq', values: ['1'] });
    expect(t.steps).toHaveLength(2);
    expect(current(t).label).toBe('Account ≠ 1');
    expect(goTo(t, 9)).toBe(t);
  });

  it('removes a filter as a new step', () => {
    let t = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    t = addFilter(t, cfg, { field: 'account', op: 'eq', values: ['35'] });
    t = removeFilter(t, cfg, 0);
    expect(current(t).filters).toEqual([]);
    expect(current(t).label).toBe('without Account = 35');
    expect(removeFilter(t, cfg, 5)).toBe(t);
  });

  it('keeps the original trail unchanged (immutability)', () => {
    const t = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    const before = JSON.stringify(t);
    addFilter(t, cfg, { field: 'account', op: 'eq', values: ['35'] });
    withContext(t, { env: 'staging' });
    expect(JSON.stringify(t)).toBe(before);
  });
});

describe('fields', () => {
  it('maps a raw path to its Canonical Field when it belongs to an active source', () => {
    expect(canonicalFor(cfg, 'ctx.request_id', [])).toBe('request_id');
    expect(canonicalFor(cfg, 'ctx.request_id', ['gateway'])).toBeUndefined();
    expect(filterFor(cfg, 'accountId', '35', 'eq', ['gateway'])).toEqual({ field: 'account', op: 'eq', values: ['35'] });
    expect(filterFor(cfg, 'status', '500', 'neq', [])).toEqual({ field: 'status', raw: true, op: 'neq', values: ['500'] });
  });
});

describe('drill-down from aggregated rows', () => {
  it('turns group-by columns into filters and lists entries', () => {
    const t = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    const row = { method: 'POST', route: 'cart.items.store', errors: '12' };
    expect(rowFilters(cfg, current(t), row)).toEqual([
      { field: 'http_method', op: 'eq', values: ['POST'] },
      { field: 'route', op: 'eq', values: ['cart.items.store'] },
    ]);
    const next = current(showEntries(t, cfg, row));
    expect(next.mode).toBe('entries');
    expect(next.label).toBe('POST · cart.items.store → entries');
  });

  it('skips bin columns', () => {
    const s = { ...adHocStep('stats count(*) by bin(5m)'), sources: [] };
    expect(rowFilters(cfg, s, { 'bin(5m)': '2026-12-11 10:00:00.000', 'count(*)': '3' })).toEqual([]);
  });
});

describe('group by', () => {
  it('groups a canonical field with coalesce across active sources', () => {
    const t = newTrail(ctx, { ...adHocStep('filter status >= 500\n| sort @timestamp desc'), sources: [] });
    const s = current(groupBy(t, cfg, 'request_id', false));
    expect(s.text).toBe(
      'filter status >= 500\n| fields coalesce(`resp_headers.X-Request-Id.0`, requestId, ctx.request_id) as request_id\n| stats count(*) as count by request_id\n| sort count desc',
    );
  });

  it('groups a composite field by its parts', () => {
    const t = newTrail(ctx, { ...adHocStep(''), sources: ['gateway'] });
    const s = current(groupBy(t, cfg, 'endpoint', false));
    expect(s.text).toBe('fields method as http_method, route as route\n| stats count(*) as count by http_method, route\n| sort count desc');
  });

  it('groups a raw path, keeping the query filters before stats', () => {
    const t = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    const s = current(groupBy(t, cfg, 'apiKeyId', true));
    expect(s.text).toBe('filter status >= 500\n| stats count(*) as count by apiKeyId\n| sort count desc');
    expect(entriesPrefix({ ...s, text: 'filter a = "x|y" | parse @message "*" as z | sort b' })).toBe('filter a = "x|y"\n| parse @message "*" as z\n| ');
  });
});

describe('follow-ups and request sets', () => {
  const target: SavedQuery = { id: 'request-timeline', name: 'Request timeline', query: 'filter {{request}}', params: [{ name: 'request', field: 'request_id' }] };

  it('binds row columns to params', () => {
    const t = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    const s = current(followUp(t, target, { request: 'requestId' }, { requestId: '01ABC' }));
    expect(s.queryId).toBe('request-timeline');
    expect(s.paramValues).toEqual({ request: '01ABC' });
  });

  it('restricts a target to a request set', () => {
    const t = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    const s = current(requestSetStep(t, cfg, target, ['a', 'b'], { count: 2, total: 2, saturated: false }, 'Request timeline'));
    expect(s.filters).toEqual([{ field: 'request_id', op: 'in', values: ['a', 'b'] }]);
    expect(s.label).toBe('2 requests · Request timeline');
  });
});

describe('URL encoding', () => {
  it('round-trips a trail, including unicode', () => {
    const t = addFilter(newTrail(ctx, stepFromSaved(errorsByEndpoint)), cfg, { field: 'msg', raw: true, op: 'eq', values: ['città ✓'] });
    expect(decodeTrail(encodeTrail(t))).toEqual(t);
    expect(trailFromHash(hashFor(t))).toEqual(t);
  });

  it('rejects garbage and other versions', () => {
    expect(decodeTrail('nope')).toBeNull();
    expect(decodeTrail('v2.abc')).toBeNull();
    expect(decodeTrail('v1.!!!')).toBeNull();
    expect(trailFromHash('#x=1')).toBeNull();
  });

  it('clamps an out-of-range cursor', () => {
    const t = { ...newTrail(ctx, stepFromSaved(errorsByEndpoint)), cursor: 7 };
    expect(decodeTrail(encodeTrail(t))?.cursor).toBe(0);
  });
});

describe('review fixes', () => {
  it('turns an empty group value into an "is empty" filter', () => {
    const s = { ...adHocStep('stats count(*) by apiKeyId, route'), sources: ['gateway'] };
    expect(rowFilters(cfg, s, { apiKeyId: '', route: 'r', 'count(*)': '9' })).toEqual([
      { field: 'apiKeyId', raw: true, op: 'absent', values: [] },
      { field: 'route', op: 'eq', values: ['r'] },
    ]);
  });

  it('keeps non-presentational commands when regrouping, like the Go compiler', () => {
    const s = { ...adHocStep('filter a = 1 | dedup b | fields c | sort d | stats count(*) by e'), sources: [] };
    expect(entriesPrefix(s)).toBe('filter a = 1\n| dedup b\n| ');
  });

  it('refuses to group by a field absent from the active sources', () => {
    const t = newTrail(ctx, { ...adHocStep(''), sources: ['application'] });
    expect(() => groupBy(t, cfg, 'route', false)).toThrow('not available');
  });

  it('rejects links with malformed steps or ranges', () => {
    const good = newTrail(ctx, stepFromSaved(errorsByEndpoint));
    const badStep = { ...good, steps: [{ ...good.steps[0], filters: 'x' }] } as unknown as typeof good;
    const badRange = { ...good, ctx: { ...good.ctx, range: { kind: 'relative', ms: -1 } } } as unknown as typeof good;
    expect(decodeTrail(encodeTrail(badStep))).toBeNull();
    expect(decodeTrail(encodeTrail(badRange))).toBeNull();
  });
});

describe('Compare (D54)', () => {
  const grouped = () => newTrail(ctx, stepFromSaved(errorsByEndpoint));

  it('round-trips a step compared with a baseline through the link, still v1', () => {
    for (const compare of [
      { kind: 'previous' as const },
      { kind: 'shift' as const, ms: 86400000 },
      { kind: 'range' as const, start: 1, end: 2 },
      { kind: 'env' as const, env: 'staging' },
    ]) {
      const t = setCompare(grouped(), compare);
      expect(encodeTrail(t).startsWith(`v${TRAIL_VERSION}.`)).toBe(true);
      expect(decodeTrail(encodeTrail(t))).toEqual(t);
    }
    expect(TRAIL_VERSION).toBe(1);
  });

  it('opens old links without compare', () => {
    const t = grouped();
    expect(current(decodeTrail(encodeTrail(t))!).compare).toBeUndefined();
  });

  it('rejects a link with a malformed compare', () => {
    const bad = { ...grouped(), steps: [{ ...grouped().steps[0], compare: { kind: 'shift', ms: -5 } }] } as unknown as Trail;
    expect(decodeTrail(encodeTrail(bad))).toBeNull();
  });

  it('changes the current step in place and turns off with undefined', () => {
    const t = setCompare(grouped(), { kind: 'previous' });
    expect(t.steps).toHaveLength(1);
    expect(current(t).compare).toEqual({ kind: 'previous' });
    expect(current(setCompare(t, undefined)).compare).toBeUndefined();
    expect('compare' in current(setCompare(t, undefined))).toBe(false);
  });

  it('does not carry over to the next Drill-down step, so the baseline never runs unasked', () => {
    const t = setCompare(grouped(), { kind: 'previous' });
    const next = addFilter(t, cfg, { field: 'account', op: 'eq', values: ['35'] });
    expect(current(next).compare).toBeUndefined();
    expect(next.steps[0].compare).toEqual({ kind: 'previous' });
  });
});
