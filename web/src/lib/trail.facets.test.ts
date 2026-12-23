import { describe, expect, it } from 'vitest';
import type { ConfigSummary } from './types';
import { adHocStep, canonicalOf, current, filterFor, narrowSources, newTrail } from './trail';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: {} },
    { name: 'gateway', label: 'API gateway', match: {} },
    { name: 'application', match: {} },
  ],
  canonicalFields: {
    account: { type: 'int', label: 'Account', paths: { gateway: 'accountId', application: 'ctx.account_id' } },
    http_method: { type: 'string', paths: { access: 'request.method', gateway: 'method' } },
    route: { type: 'string', paths: { gateway: 'route' } },
    endpoint: { type: 'string', label: 'Endpoint', composite: ['http_method', 'route'] },
  },
  guardrails: { defaultRangeMs: 3600000, confirmRangeOverMs: 0, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
};

const ctx = { env: 'staging', apps: [], range: { kind: 'relative' as const, ms: 3600000 } };

describe('canonicalOf', () => {
  it('maps a raw path to its Canonical Field, or takes a Canonical Field by name', () => {
    expect(canonicalOf(cfg, 'accountId', [])).toBe('account');
    expect(canonicalOf(cfg, 'endpoint', [])).toBe('endpoint');
    expect(canonicalOf(cfg, 'ctx.api_key_id', [])).toBeUndefined();
  });

  it('lets a facet filter on a composite Canonical Field by name', () => {
    expect(filterFor(cfg, 'endpoint', 'GET orders.index', 'eq', [])).toEqual({
      field: 'endpoint',
      op: 'eq',
      values: ['GET orders.index'],
    });
  });
});

describe('narrowSources', () => {
  it('keeps only one Log Source as a new step', () => {
    const t = narrowSources(newTrail(ctx, adHocStep()), cfg, 'gateway', 'eq');
    expect(t.steps).toHaveLength(2);
    expect(current(t).sources).toEqual(['gateway']);
    expect(current(t).label).toBe('Log Source = API gateway');
  });

  it('excludes one Log Source from those selected, or from all when none is', () => {
    const all = narrowSources(newTrail(ctx, adHocStep()), cfg, 'access', 'neq');
    expect(current(all).sources).toEqual(['gateway', 'application']);
    expect(current(all).label).toBe('Log Source ≠ access');
    const some = narrowSources(newTrail(ctx, { ...adHocStep(), sources: ['access', 'gateway'] }), cfg, 'access', 'neq');
    expect(current(some).sources).toEqual(['gateway']);
  });

  it('changes nothing for a source that is not configured or would leave none', () => {
    const t = newTrail(ctx, { ...adHocStep(), sources: ['gateway'] });
    expect(narrowSources(t, cfg, 'other', 'eq')).toBe(t);
    expect(narrowSources(t, cfg, 'gateway', 'neq')).toBe(t);
  });
});
