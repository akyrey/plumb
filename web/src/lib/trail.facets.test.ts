import { describe, expect, it } from 'vitest';
import type { ConfigSummary } from './types';
import { adHocStep, canonicalOf, current, filterFor, narrowSources, newTrail } from './trail';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: {} },
    { name: 'usage', match: {} },
    { name: 'application', match: {} },
  ],
  canonicalFields: {
    tenant: { type: 'int', label: 'Tenant', paths: { usage: 'TenantId', application: 'extra.tenantId' } },
    http_method: { type: 'string', paths: { access: 'request.method', usage: 'method' } },
    route: { type: 'string', paths: { usage: 'route' } },
    endpoint: { type: 'string', label: 'Endpoint', composite: ['http_method', 'route'] },
  },
  guardrails: { defaultRangeMs: 3600000, confirmRangeOverMs: 0, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
};

const ctx = { env: 'staging', apps: [], range: { kind: 'relative' as const, ms: 3600000 } };

describe('canonicalOf', () => {
  it('maps a raw path to its Canonical Field, or takes a Canonical Field by name', () => {
    expect(canonicalOf(cfg, 'TenantId', [])).toBe('tenant');
    expect(canonicalOf(cfg, 'endpoint', [])).toBe('endpoint');
    expect(canonicalOf(cfg, 'extra.clientId', [])).toBeUndefined();
  });

  it('lets a facet filter on a composite Canonical Field by name', () => {
    expect(filterFor(cfg, 'endpoint', 'GET api.v1.orders.index', 'eq', [])).toEqual({
      field: 'endpoint',
      op: 'eq',
      values: ['GET api.v1.orders.index'],
    });
  });
});

describe('narrowSources', () => {
  it('keeps only one Log Source as a new step', () => {
    const t = narrowSources(newTrail(ctx, adHocStep()), cfg, 'usage', 'eq');
    expect(t.steps).toHaveLength(2);
    expect(current(t).sources).toEqual(['usage']);
    expect(current(t).label).toBe('Log Source = usage');
  });

  it('excludes one Log Source from those selected, or from all when none is', () => {
    const all = narrowSources(newTrail(ctx, adHocStep()), cfg, 'access', 'neq');
    expect(current(all).sources).toEqual(['usage', 'application']);
    expect(current(all).label).toBe('Log Source ≠ access');
    const some = narrowSources(newTrail(ctx, { ...adHocStep(), sources: ['access', 'usage'] }), cfg, 'access', 'neq');
    expect(current(some).sources).toEqual(['usage']);
  });

  it('changes nothing for a source that is not configured or would leave none', () => {
    const t = newTrail(ctx, { ...adHocStep(), sources: ['usage'] });
    expect(narrowSources(t, cfg, 'other', 'eq')).toBe(t);
    expect(narrowSources(t, cfg, 'usage', 'neq')).toBe(t);
  });
});
