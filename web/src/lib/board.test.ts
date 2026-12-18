import { describe, expect, it } from 'vitest';
import type { BoardConfig, ConfigSummary, Row } from './types';
import {
  boardStep,
  breaches,
  endpointEntriesStep,
  failingRequestsStep,
  formatBoardSort,
  needsManualRun,
  parseBoardSort,
  sortEndpoints,
  sparkPath,
  toEndpointRows,
  trendSeries,
  type EndpointRow,
} from './board';
import { decodeTrail, encodeTrail, newTrail } from './trail';

const board: BoardConfig = {
  name: 'Endpoint health',
  source: 'usage',
  latency: { path: 'Latency', unit: 'ms' },
  trend: true,
  failing: 'request-set-logs',
  minRequests: 10,
  thresholds: { serverErrorPercent: 2, clientErrorPercent: 15, p95Ms: 500, p99Ms: 1000 },
  endpointColumns: ['http_method', 'route'],
};

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [{ name: 'usage', match: { equals: { type: 'api_usage' } } }],
  canonicalFields: {
    http_method: { type: 'string', paths: { usage: 'method' } },
    route: { type: 'string', paths: { usage: 'route' } },
    endpoint: { type: 'string', composite: ['http_method', 'route'] },
    status: { type: 'int', paths: { usage: 'http.status-code' } },
  },
  guardrails: { defaultRangeMs: 3_600_000, confirmRangeOverMs: 604_800_000, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
  board,
};

const raw: Row[] = [
  { http_method: 'GET', route: 'api.v1.categories.index', requests: '400', errors: '8', server_errors: '0', p50: '30', p95: '60', p99: '90' },
  { http_method: 'POST', route: 'api.v1.orders.store', requests: '100', errors: '9', server_errors: '4', p50: '300', p95: '900.5', p99: '3000' },
  { http_method: 'GET', route: 'api.v1.rare', requests: '3', errors: '3', server_errors: '3', p50: '5000', p95: '5000', p99: '5000' },
  { http_method: 'GET', route: 'api.v1.no.latency', requests: '20', errors: '0', server_errors: '0', p50: '', p95: '', p99: '' },
];

function row(rows: EndpointRow[], route: string): EndpointRow {
  const r = rows.find((x) => x.parts.route === route);
  if (!r) throw new Error(`no row ${route}`);
  return r;
}

describe('toEndpointRows', () => {
  it('names the Endpoint by method and route and derives the rates', () => {
    const rows = toEndpointRows(raw, board);
    const orders = row(rows, 'api.v1.orders.store');
    expect(orders.endpoint).toBe('POST api.v1.orders.store');
    expect(orders.requests).toBe(100);
    expect(orders.serverErrors).toBe(4);
    expect(orders.clientErrors).toBe(5);
    expect(orders.serverErrorPct).toBeCloseTo(4);
    expect(orders.clientErrorPct).toBeCloseTo(5);
    expect(orders.p95).toBeCloseTo(900.5);
  });

  it('converts seconds to milliseconds and keeps missing latency empty', () => {
    const rows = toEndpointRows(raw, { ...board, latency: { path: 'd', unit: 's' } });
    expect(row(rows, 'api.v1.categories.index').p50).toBe(30_000);
    expect(row(rows, 'api.v1.no.latency').p99).toBeNull();
  });

  it('uses the endpoint column itself when the field is not composite', () => {
    const rows = toEndpointRows([{ endpoint: 'GET x', requests: '1', errors: '0', server_errors: '0' }], { ...board, endpointColumns: ['endpoint'] });
    expect(rows[0].endpoint).toBe('GET x');
  });
});

describe('breaches', () => {
  const rows = toEndpointRows(raw, board);

  it('flags every figure over its threshold', () => {
    expect(breaches(row(rows, 'api.v1.orders.store'), board)).toEqual(['serverErrorPct', 'p95', 'p99']);
    expect(breaches(row(rows, 'api.v1.categories.index'), board)).toEqual([]);
  });

  it('never flags an Endpoint with fewer Requests than minRequests', () => {
    expect(breaches(row(rows, 'api.v1.rare'), board)).toEqual([]);
    expect(breaches(row(rows, 'api.v1.rare'), { ...board, minRequests: 0 })).toEqual(['serverErrorPct', 'p95', 'p99']);
  });

  it('ignores thresholds that are not set', () => {
    expect(breaches(row(rows, 'api.v1.orders.store'), { ...board, thresholds: {} })).toEqual([]);
  });
});

describe('sortEndpoints', () => {
  const rows = toEndpointRows(raw, board);

  it('sorts by a figure, empty values last either way', () => {
    const routes = (s: EndpointRow[]) => s.map((r) => r.parts.route);
    expect(routes(sortEndpoints(rows, { key: 'p99', desc: true }))).toEqual(['api.v1.rare', 'api.v1.orders.store', 'api.v1.categories.index', 'api.v1.no.latency']);
    expect(routes(sortEndpoints(rows, { key: 'p99', desc: false }))).toEqual(['api.v1.categories.index', 'api.v1.orders.store', 'api.v1.rare', 'api.v1.no.latency']);
  });

  it('sorts by Endpoint name and does not touch its input', () => {
    const before = rows.map((r) => r.endpoint);
    expect(sortEndpoints(rows, { key: 'endpoint', desc: false })[0].endpoint).toBe('GET api.v1.categories.index');
    expect(rows.map((r) => r.endpoint)).toEqual(before);
  });

  it('round-trips the sort through its text form, falling back to requests', () => {
    expect(parseBoardSort(formatBoardSort({ key: 'serverErrorPct', desc: false }))).toEqual({ key: 'serverErrorPct', desc: false });
    expect(parseBoardSort(undefined)).toEqual({ key: 'requests', desc: true });
    expect(parseBoardSort('bogus:desc')).toEqual({ key: 'requests', desc: true });
  });
});

describe('trendSeries', () => {
  it('lines buckets up on the range and fills gaps with zero', () => {
    const t0 = Date.UTC(2026, 11, 12, 9, 0);
    const trend: Row[] = [
      { http_method: 'GET', route: 'a', 'bin(5m)': '2026-12-12 09:00:00.000', requests: '4', server_errors: '1' },
      { http_method: 'GET', route: 'a', 'bin(5m)': '2026-12-12 09:10:00.000', requests: '2', server_errors: '0' },
      { http_method: 'GET', route: 'b', 'bin(5m)': '2026-12-12 09:05:00.000', requests: '7', server_errors: '0' },
    ];
    const series = trendSeries(trend, board, 5 * 60_000, { start: t0, end: t0 + 15 * 60_000 });
    expect(series.get('GET a')).toEqual({ requests: [4, 0, 2], serverErrors: [1, 0, 0] });
    expect(series.get('GET b')?.requests).toEqual([0, 7, 0]);
  });

  it('gives up on a bin that would make too many points', () => {
    expect(trendSeries([], board, 1, { start: 0, end: 1e9 }).size).toBe(0);
  });
});

describe('sparkPath', () => {
  it('scales values into the box, top is the largest', () => {
    expect(sparkPath([0, 5, 10], 20, 10)).toBe('M0,10L10,5L20,0');
  });

  it('draws a flat line for no traffic and nothing for no points', () => {
    expect(sparkPath([0, 0], 10, 10)).toBe('M0,10L10,10');
    expect(sparkPath([], 10, 10)).toBe('');
  });
});

describe('needsManualRun', () => {
  it('holds a dangerous Environment over the default range, nothing else', () => {
    expect(needsManualRun(true, 2 * 3_600_000, 3_600_000)).toBe(true);
    expect(needsManualRun(true, 3_600_000, 3_600_000)).toBe(false);
    expect(needsManualRun(false, 30 * 86_400_000, 3_600_000)).toBe(false);
  });
});

describe('steps', () => {
  const orders = toEndpointRows(raw, board)[1];

  it('a board step survives a link', () => {
    const step = { ...boardStep(board), boardSort: 'p95:desc' };
    expect(step.mode).toBe('board');
    expect(step.sources).toEqual(['usage']);
    const t = newTrail({ env: 'staging', apps: [], range: { kind: 'relative', ms: 3_600_000 } }, step);
    expect(decodeTrail(encodeTrail(t))?.steps[0]).toEqual(step);
  });

  it('rejects a link with an unknown board sort', () => {
    const step = { ...boardStep(board), boardSort: 'nope:up' };
    const t = newTrail({ env: 'staging', apps: [], range: { kind: 'relative', ms: 3_600_000 } }, step);
    expect(decodeTrail(encodeTrail(t))).toBeNull();
  });

  it('lists an Endpoint’s entries in the board source', () => {
    const step = endpointEntriesStep(board, orders);
    expect(step.mode).toBe('query');
    expect(step.sources).toEqual(['usage']);
    expect(step.filters).toEqual([{ field: 'endpoint', op: 'eq', values: ['POST api.v1.orders.store'] }]);
    expect(step.label).toBe('POST api.v1.orders.store');
  });

  it('lists an Endpoint’s failing Requests by the status Canonical Field', () => {
    const step = failingRequestsStep(cfg, board, orders);
    expect(step.text).toBe('filter `http.status-code` >= 500\n| sort @timestamp desc');
    expect(step.filters).toEqual([{ field: 'endpoint', op: 'eq', values: ['POST api.v1.orders.store'] }]);
    expect(step.label).toBe('POST api.v1.orders.store · 5xx');
  });
});
