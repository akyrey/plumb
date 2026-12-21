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
  source: 'gateway',
  fields: ['account', 'api_key'],
  failing: 'request-set-logs',
  exceptionSources: { account: ['application'] },
  endpointColumns: ['http_method', 'route'],
};

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [],
  canonicalFields: {
    request_id: { type: 'string', label: 'Request', paths: { gateway: 'requestId' } },
    account: { type: 'int', label: 'Account', paths: { gateway: 'accountId', application: 'ctx.account_id' } },
    api_key: { type: 'string', label: 'API key', paths: { gateway: 'apiKeyId' } },
    status: { type: 'int', label: 'Status', paths: { gateway: 'status' } },
    http_method: { type: 'string', paths: { gateway: 'method' } },
    route: { type: 'string', paths: { gateway: 'route' } },
    endpoint: { type: 'string', label: 'Endpoint', composite: ['http_method', 'route'] },
  },
  guardrails: { defaultRangeMs: 3_600_000, confirmRangeOverMs: 0, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
  profiles,
};

const ctx = { env: 'production', apps: [], range: { kind: 'relative' as const, ms: 3_600_000 } };

const row = (method: string, route: string, api_key: string, requests: number, errors: number, server: number) => ({
  http_method: method,
  route,
  api_key,
  requests: String(requests),
  errors: String(errors),
  server_errors: String(server),
});

describe('which fields have a profile', () => {
  it('offers the configured fields only', () => {
    expect(canProfile(cfg, 'account')).toBe(true);
    expect(canProfile(cfg, 'api_key')).toBe(true);
    expect(canProfile(cfg, 'route')).toBe(false);
  });

  it('offers none when the team config has no profiles', () => {
    expect(canProfile({ ...cfg, profiles: undefined }, 'account')).toBe(false);
  });
});

describe('profileStep', () => {
  it('is a profile step over the profile source, filtered on the value, at the row maximum', () => {
    const s = profileStep(cfg, 'account', '35');
    expect(s).toMatchObject({
      label: 'Account 35',
      mode: 'profile',
      profile: 'account',
      sources: ['gateway'],
      filters: [{ field: 'account', op: 'eq', values: ['35'] }],
      limit: INSIGHTS_ROW_LIMIT,
    });
    expect(profileValue(s)).toBe('35');
  });

  it('sends the profiled field to the server', () => {
    expect(toInput(profileStep(cfg, 'account', '35')).profile).toBe('account');
  });

  it('round-trips through the URL and rejects a bad profile field', () => {
    const t = newTrail(ctx, profileStep(cfg, 'api_key', 'c3'));
    expect(current(decodeTrail(encodeTrail(t))!)).toMatchObject({ mode: 'profile', profile: 'api_key' });
    expect(decodeTrail(encodeTrail(newTrail(ctx, { ...profileStep(cfg, 'account', '1'), profile: 7 as unknown as string })))).toBeNull();
  });
});

describe('summarizeProfile', () => {
  const rows = [
    row('GET', 'a.index', 'c1', 100, 12, 10),
    row('GET', 'a.index', 'c2', 50, 5, 0),
    row('POST', 'b.store', 'c1', 20, 20, 20),
    row('DELETE', 'c.destroy', '', 5, 0, 0),
  ];
  const s = summarizeProfile(rows, profiles, 'account');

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
    expect(s.counterparts[0].field).toBe('api_key');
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
    const rows = exceptionRows([{ exception_class: 'BoomError', count: '3', plumb_last_seen: '2026-12-18 10:00:00.000' }]);
    expect(rows).toEqual([{ cls: 'BoomError', count: 3, lastSeen: Date.UTC(2026, 11, 18, 10) }]);
  });
});

describe('drill-downs', () => {
  const account = profileStep(cfg, 'account', '35');

  it('opens the entries of the profile, of one Endpoint, of one counterpart', () => {
    const all = drillStep(cfg, account, {});
    expect(all).toMatchObject({ mode: 'query', sources: ['gateway'], filters: [{ field: 'account', op: 'eq', values: ['35'] }], text: 'sort @timestamp desc' });
    expect(all.profile).toBeUndefined();

    const ep = drillStep(cfg, account, { endpoint: 'GET a.index' });
    expect(ep.filters).toEqual([
      { field: 'account', op: 'eq', values: ['35'] },
      { field: 'endpoint', op: 'eq', values: ['GET a.index'] },
    ]);
    expect(ep.label).toBe('Account 35 · GET a.index');

    const none = drillStep(cfg, account, { counterpart: { field: 'api_key', value: '' } });
    expect(none.filters[1]).toEqual({ field: 'api_key', op: 'absent', values: [] });
  });

  it('narrows to 5xx or 4xx in the step text', () => {
    expect(drillStep(cfg, account, { status: '5xx' }).text).toBe('filter status >= 500\n| sort @timestamp desc');
    expect(drillStep(cfg, account, { status: '4xx' }).text).toBe('filter status >= 400 and status < 500\n| sort @timestamp desc');
    expect(failingStep(cfg, account)).toMatchObject({ text: 'filter status >= 500\n| sort @timestamp desc', label: 'Account 35 · 5xx' });
  });

  it('opens one exception class from the exception sources', () => {
    expect(exceptionStep(cfg, account, 'BoomError')).toMatchObject({
      sources: ['application'],
      filters: [
        { field: 'account', op: 'eq', values: ['35'] },
        { field: 'exception_class', op: 'eq', values: ['BoomError'] },
      ],
      mode: 'query',
    });
  });
});
