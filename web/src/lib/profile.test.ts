import { describe, expect, it } from 'vitest';
import type { ConfigSummary, ProfilesConfig } from './types';
import {
  canProfile,
  drillStep,
  exceptionRows,
  exceptionStep,
  failingStep,
  profileStep,
  profileValue,
  summarizeProfile,
  topBy,
  trendChart,
} from './profile';
import { current, decodeTrail, encodeTrail, INSIGHTS_ROW_LIMIT, newTrail, toInput } from './trail';

const profiles: ProfilesConfig = {
  source: 'usage',
  fields: ['tenant', 'integrator'],
  failing: 'request-set-logs',
  exceptionSources: { tenant: ['application'] },
  endpointColumns: ['http_method', 'route'],
};

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [],
  canonicalFields: {
    request_id: { type: 'string', label: 'Request', paths: { usage: 'requestId' } },
    tenant: { type: 'int', label: 'Tenant', paths: { usage: 'TenantId', application: 'extra.tenantId' } },
    integrator: { type: 'string', label: 'Integrator', paths: { usage: 'ClientId' } },
    status: { type: 'int', label: 'Status', paths: { usage: 'status' } },
    http_method: { type: 'string', paths: { usage: 'method' } },
    route: { type: 'string', paths: { usage: 'route' } },
    endpoint: { type: 'string', label: 'Endpoint', composite: ['http_method', 'route'] },
  },
  guardrails: { defaultRangeMs: 3_600_000, confirmRangeOverMs: 0, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
  profiles,
};

const ctx = { env: 'production', apps: [], range: { kind: 'relative' as const, ms: 3_600_000 } };

const row = (method: string, route: string, integrator: string, requests: number, errors: number, server: number) => ({
  http_method: method,
  route,
  integrator,
  requests: String(requests),
  errors: String(errors),
  server_errors: String(server),
});

describe('which fields have a profile', () => {
  it('offers the configured fields only', () => {
    expect(canProfile(cfg, 'tenant')).toBe(true);
    expect(canProfile(cfg, 'integrator')).toBe(true);
    expect(canProfile(cfg, 'route')).toBe(false);
  });

  it('offers none when the team config has no profiles', () => {
    expect(canProfile({ ...cfg, profiles: undefined }, 'tenant')).toBe(false);
  });
});

describe('profileStep', () => {
  it('is a profile step over the profile source, filtered on the value, at the row maximum', () => {
    const s = profileStep(cfg, 'tenant', '35');
    expect(s).toMatchObject({
      label: 'Tenant 35',
      mode: 'profile',
      profile: 'tenant',
      sources: ['usage'],
      filters: [{ field: 'tenant', op: 'eq', values: ['35'] }],
      limit: INSIGHTS_ROW_LIMIT,
    });
    expect(profileValue(s)).toBe('35');
  });

  it('sends the profiled field to the server', () => {
    expect(toInput(profileStep(cfg, 'tenant', '35')).profile).toBe('tenant');
  });

  it('round-trips through the URL and rejects a bad profile field', () => {
    const t = newTrail(ctx, profileStep(cfg, 'integrator', 'c3'));
    expect(current(decodeTrail(encodeTrail(t))!)).toMatchObject({ mode: 'profile', profile: 'integrator' });
    expect(decodeTrail(encodeTrail(newTrail(ctx, { ...profileStep(cfg, 'tenant', '1'), profile: 7 as unknown as string })))).toBeNull();
  });
});

describe('summarizeProfile', () => {
  const rows = [
    row('GET', 'a.index', 'c1', 100, 12, 10),
    row('GET', 'a.index', 'c2', 50, 5, 0),
    row('POST', 'b.store', 'c1', 20, 20, 20),
    row('DELETE', 'c.destroy', '', 5, 0, 0),
  ];
  const s = summarizeProfile(rows, profiles, 'tenant');

  it('adds up the totals', () => {
    expect(s.total).toMatchObject({ requests: 175, serverErrors: 30, clientErrors: 7 });
    expect(s.total.serverErrorPct).toBeCloseTo(17.14, 1);
  });

  it('adds up each Endpoint over its counterparts', () => {
    const a = s.endpoints.find((e) => e.endpoint === 'GET a.index')!;
    expect(a).toMatchObject({ requests: 150, serverErrors: 10, clientErrors: 7, parts: { http_method: 'GET', route: 'a.index' } });
  });

  it('adds up each counterpart over the Endpoints, busiest first, keeping missing values', () => {
    expect(s.counterparts).toHaveLength(1);
    expect(s.counterparts[0].field).toBe('integrator');
    expect(s.counterparts[0].values.map((v) => [v.value, v.requests])).toEqual([
      ['c1', 120],
      ['c2', 50],
      ['', 5],
    ]);
  });

  it('ranks Endpoints by volume and by errors, leaving out those without errors', () => {
    expect(topBy(s.endpoints, 'requests', 2).map((e) => e.endpoint)).toEqual(['GET a.index', 'POST b.store']);
    expect(topBy(s.endpoints, 'errors', 5).map((e) => e.endpoint)).toEqual(['POST b.store', 'GET a.index']);
  });
});

describe('trendChart', () => {
  it('draws Requests, 5xx and 4xx per bin, in time order', () => {
    const rows = [
      { 'bin(5m)': '2026-12-18 10:05:00.000', requests: '4', errors: '3', server_errors: '1' },
      { 'bin(5m)': '2026-12-18 10:00:00.000', requests: '10', errors: '0', server_errors: '0' },
    ];
    const c = trendChart(rows)!;
    expect(c.xs).toEqual([Date.UTC(2026, 11, 18, 10, 0) / 1000, Date.UTC(2026, 11, 18, 10, 5) / 1000]);
    expect(c.series).toEqual([
      { label: 'Requests', values: [10, 4] },
      { label: '5xx', values: [0, 1] },
      { label: '4xx', values: [0, 2] },
    ]);
  });

  it('is null without rows', () => {
    expect(trendChart([])).toBeNull();
  });
});

describe('exceptionRows', () => {
  it('reads class, count and last seen', () => {
    const rows = exceptionRows([{ exception_class: 'App\\Boom', count: '3', plumb_last_seen: '2026-12-18 10:00:00.000' }]);
    expect(rows).toEqual([{ cls: 'App\\Boom', count: 3, lastSeen: Date.UTC(2026, 11, 18, 10) }]);
  });
});

describe('drill-downs', () => {
  const tenant = profileStep(cfg, 'tenant', '35');

  it('opens the entries of the profile, of one Endpoint, of one counterpart', () => {
    const all = drillStep(cfg, tenant, {});
    expect(all).toMatchObject({ mode: 'query', sources: ['usage'], filters: [{ field: 'tenant', op: 'eq', values: ['35'] }], text: 'sort @timestamp desc' });
    expect(all.profile).toBeUndefined();

    const ep = drillStep(cfg, tenant, { endpoint: 'GET a.index' });
    expect(ep.filters).toEqual([
      { field: 'tenant', op: 'eq', values: ['35'] },
      { field: 'endpoint', op: 'eq', values: ['GET a.index'] },
    ]);
    expect(ep.label).toBe('Tenant 35 · GET a.index');

    const none = drillStep(cfg, tenant, { counterpart: { field: 'integrator', value: '' } });
    expect(none.filters[1]).toEqual({ field: 'integrator', op: 'absent', values: [] });
  });

  it('narrows to 5xx or 4xx in the step text', () => {
    expect(drillStep(cfg, tenant, { status: '5xx' }).text).toBe('filter status >= 500\n| sort @timestamp desc');
    expect(drillStep(cfg, tenant, { status: '4xx' }).text).toBe('filter status >= 400 and status < 500\n| sort @timestamp desc');
    expect(failingStep(cfg, tenant)).toMatchObject({ text: 'filter status >= 500\n| sort @timestamp desc', label: 'Tenant 35 · 5xx' });
  });

  it('opens one exception class from the exception sources', () => {
    expect(exceptionStep(cfg, tenant, 'App\\Boom')).toMatchObject({
      sources: ['application'],
      filters: [
        { field: 'tenant', op: 'eq', values: ['35'] },
        { field: 'exception_class', op: 'eq', values: ['App\\Boom'] },
      ],
      mode: 'query',
    });
  });
});
