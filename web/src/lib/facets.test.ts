import { describe, expect, it } from 'vitest';
import type { ConfigSummary, Row } from './types';
import { prepare } from './results';
import {
  computeFacet,
  computeFacets,
  facetSpecs,
  facetValue,
  parseFacetPaths,
  SOURCE_FACET,
  splitTop,
  withFacetPath,
  withoutFacetPath,
  type FacetSpec,
  showsFacets,
  withStepSource,
} from './facets';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: {} },
    { name: 'gateway', match: {} },
    { name: 'application', match: {} },
  ],
  canonicalFields: {
    request_id: { type: 'string', paths: { access: 'resp_headers.X-Request-Id.0', gateway: 'requestId', application: 'ctx.request_id' } },
    account: { type: 'int', label: 'Account', paths: { gateway: 'accountId', application: 'ctx.account_id' } },
    http_method: { type: 'string', paths: { access: 'request.method', gateway: 'method' } },
    route: { type: 'string', paths: { gateway: 'route' } },
    endpoint: { type: 'string', label: 'Endpoint', composite: ['http_method', 'route'] },
    status: { type: 'int', label: 'Status', paths: { access: 'status', gateway: 'status' } },
  },
  guardrails: { defaultRangeMs: 3600000, confirmRangeOverMs: 0, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
};

function row(source: string, entry: Record<string, unknown>): Row {
  return { '@timestamp': '2026-12-11 10:00:00.000', '@source': source, '@message': JSON.stringify(entry) };
}

const rows = prepare([
  row('gateway', { accountId: '35', method: 'GET', route: 'orders.index', status: 200 }),
  row('gateway', { accountId: '35', method: 'POST', route: 'orders.store', status: 500 }),
  row('application', { ctx: { account_id: 35 }, level_name: 'ERROR' }),
  row('application', { ctx: { account_id: 7 }, level_name: 'INFO' }),
  row('access', { request: { method: 'GET' }, status: 200 }),
]);

const spec = (specs: FacetSpec[], key: string) => specs.find((s) => s.key === key)!;

describe('facetSpecs', () => {
  it('offers Canonical Fields, except the request id and the parts of a composite field', () => {
    const keys = facetSpecs(cfg, rows, []).map((s) => s.key);
    expect(keys).toContain('account');
    expect(keys).toContain('endpoint');
    expect(keys).toContain('status');
    expect(keys).not.toContain('request_id');
    expect(keys).not.toContain('http_method');
    expect(keys).not.toContain('route');
  });

  it('starts with the Log Source and adds the level only when entries carry one', () => {
    const specs = facetSpecs(cfg, rows, []);
    expect(specs[0]).toEqual(SOURCE_FACET);
    expect(spec(specs, 'level_name')).toMatchObject({ kind: 'raw', field: 'level_name', label: 'Level' });
    const noLevel = facetSpecs(cfg, prepare([row('gateway', { status: 200 })]), []);
    expect(noLevel.some((s) => s.label === 'Level')).toBe(false);
  });

  it('falls back to a numeric level when there is no level_name', () => {
    const specs = facetSpecs(cfg, prepare([row('application', { level: 400 })]), []);
    expect(spec(specs, 'level')).toMatchObject({ field: 'level', label: 'Level' });
  });

  it('appends raw paths the user added, without duplicating existing facets', () => {
    const specs = facetSpecs(cfg, rows, ['ctx.api_key_id', 'level_name']);
    expect(specs.at(-1)).toMatchObject({ key: 'ctx.api_key_id', kind: 'raw', field: 'ctx.api_key_id', removable: true });
    expect(specs.filter((s) => s.key === 'level_name')).toHaveLength(1);
  });
});

describe('facetValue', () => {
  const specs = facetSpecs(cfg, rows, []);

  it('reads a Canonical Field through the path of the row’s Log Source', () => {
    expect(facetValue(cfg, spec(specs, 'account'), rows[0])).toBe('35');
    expect(facetValue(cfg, spec(specs, 'account'), rows[3])).toBe('7');
    expect(facetValue(cfg, spec(specs, 'account'), rows[4])).toBe('');
  });

  it('joins the parts of a composite field, and is missing when a part is', () => {
    expect(facetValue(cfg, spec(specs, 'endpoint'), rows[1])).toBe('POST orders.store');
    expect(facetValue(cfg, spec(specs, 'endpoint'), rows[4])).toBe('');
  });

  it('reads the Log Source and raw paths', () => {
    expect(facetValue(cfg, SOURCE_FACET, rows[2])).toBe('application');
    expect(facetValue(cfg, spec(specs, 'level_name'), rows[2])).toBe('ERROR');
  });
});

describe('computeFacet', () => {
  it('counts values, most frequent first, and the rows missing the field', () => {
    const f = computeFacet(cfg, spec(facetSpecs(cfg, rows, []), 'account'), rows);
    expect(f.values).toEqual([
      { value: '35', count: 3 },
      { value: '7', count: 1 },
    ]);
    expect(f.missing).toBe(1);
    expect(f.total).toBe(5);
  });

  it('breaks ties by value so the order is stable', () => {
    const f = computeFacet(cfg, SOURCE_FACET, rows);
    expect(f.values.map((v) => v.value)).toEqual(['application', 'gateway', 'access']);
  });
});

describe('computeFacets', () => {
  it('drops facets no row has a value for, but keeps the raw paths the user added', () => {
    const lonely = prepare([row('access', { status: 404 })]);
    const facets = computeFacets(cfg, facetSpecs(cfg, lonely, ['nope']), lonely);
    expect(facets.map((f) => f.spec.key)).toEqual(['@source', 'status', 'nope']);
    expect(facets.at(-1)!.missing).toBe(1);
  });
});

describe('splitTop', () => {
  it('shows the top values and counts the rest', () => {
    const values = Array.from({ length: 10 }, (_, i) => ({ value: String(i), count: 10 - i }));
    expect(splitTop(values, 8, false)).toEqual({ shown: values.slice(0, 8), hidden: 2 });
    expect(splitTop(values, 8, true)).toEqual({ shown: values, hidden: 0 });
  });
});

describe('stored facet paths', () => {
  it('parses only a list of non-empty strings', () => {
    expect(parseFacetPaths('["a.b", "", 3, "c"]')).toEqual(['a.b', 'c']);
    expect(parseFacetPaths('{"a":1}')).toEqual([]);
    expect(parseFacetPaths('nope')).toEqual([]);
    expect(parseFacetPaths(null)).toEqual([]);
  });

  it('adds trimmed paths once and removes them', () => {
    expect(withFacetPath(['a'], ' b ')).toEqual(['a', 'b']);
    expect(withFacetPath(['a'], 'a')).toEqual(['a']);
    expect(withFacetPath(['a'], '  ')).toEqual(['a']);
    expect(withoutFacetPath(['a', 'b'], 'a')).toEqual(['b']);
  });
});

// A Saved Query ending in `fields` returns its columns, not @message: no parsed
// entry and no Log Source on the row.
const projected = prepare([
  { '@timestamp': '2026-12-11 10:00:00.000', level_name: 'ERROR', message: 'Payment declined', 'ctx.account_id': '35', 'ctx.request_id': 'r1', 'ctx.kind': 'WEB' },
  { '@timestamp': '2026-12-11 10:00:01.000', level_name: 'ERROR', message: 'Payment declined', 'ctx.account_id': '7', 'ctx.request_id': 'r2', 'ctx.kind': 'TASK' },
  { '@timestamp': '2026-12-11 10:00:02.000', level_name: 'CRITICAL', message: 'Out of memory', 'ctx.request_id': 'r3', 'ctx.kind': 'TASK' },
]);

describe('facets of projected rows (a query ending in fields)', () => {
  it('reads a Canonical Field from the column named after one of its paths', () => {
    const account = computeFacet(cfg, spec(facetSpecs(cfg, projected, []), 'account'), projected);
    expect(account.values).toEqual([
      { value: '35', count: 1 },
      { value: '7', count: 1 },
    ]);
    expect(account.missing).toBe(1);
  });

  it('offers the level from its column', () => {
    const level = spec(facetSpecs(cfg, projected, []), 'level_name');
    expect(level).toMatchObject({ label: 'Level', kind: 'raw' });
    expect(computeFacet(cfg, level, projected).values[0]).toEqual({ value: 'ERROR', count: 2 });
  });

  it('offers every other projected column, but not timestamps, request ids or columns a Canonical Field covers', () => {
    const keys = facetSpecs(cfg, projected, []).map((s) => s.key);
    expect(keys).toContain('message');
    expect(keys).toContain('ctx.kind');
    expect(keys).not.toContain('@timestamp');
    expect(keys).not.toContain('ctx.request_id');
    expect(keys).not.toContain('ctx.account_id');
    const message = spec(facetSpecs(cfg, projected, []), 'message');
    expect(message).toMatchObject({ label: 'message', kind: 'raw' });
    expect(message.removable).toBeFalsy();
  });

  it('offers no column facets for raw entries, which have a JSON message', () => {
    const keys = facetSpecs(cfg, rows, []).map((s) => s.key);
    expect(keys).not.toContain('@message');
    expect(keys).not.toContain('@timestamp');
  });

  it('drops facets the projection has no column for', () => {
    const keys = computeFacets(cfg, facetSpecs(cfg, projected, []), projected).map((f) => f.spec.key);
    expect(keys).not.toContain('status');
    expect(keys).not.toContain('endpoint');
    expect(keys).not.toContain(SOURCE_FACET.key);
  });
});

describe('withStepSource', () => {
  it('gives rows without a Log Source the step’s only one', () => {
    const out = withStepSource(projected, ['application']);
    expect(out.every((r) => r.source === 'application')).toBe(true);
    expect(projected[0].source).toBe('');
    const src = computeFacet(cfg, SOURCE_FACET, out);
    expect(src.values).toEqual([{ value: 'application', count: 3 }]);
  });

  it('leaves rows alone when the step reads several Log Sources, or the row has its own', () => {
    expect(withStepSource(projected, ['application', 'gateway'])).toBe(projected);
    expect(withStepSource(projected, [])).toBe(projected);
    expect(withStepSource(rows, ['application'])[0].source).toBe('gateway');
  });
});

describe('showsFacets', () => {
  it('shows facets for entries and for projected rows, not for aggregated ones', () => {
    expect(showsFacets(projected.map((r) => r.raw), 'filter level >= 400 | fields level_name, message')).toBe(true);
    expect(showsFacets(rows.map((r) => r.raw), 'stats count(*) by bin(5m)')).toBe(true);
    expect(showsFacets([{ route: 'x', errors: '3' }], 'filter status >= 500 | stats count(*) as errors by route')).toBe(false);
    expect(showsFacets([{ '@pattern': 'a <*>' }], 'filter 1 | pattern @message')).toBe(false);
    expect(showsFacets([], 'fields message')).toBe(false);
  });
});

describe('facets of projected rows with a known Log Source', () => {
  it('read only that source’s path for a Canonical Field', () => {
    const gatewayOnly = withStepSource(prepare([{ 'ctx.account_id': '35', accountId: '9' }]), ['gateway']);
    const account = computeFacet(cfg, spec(facetSpecs(cfg, gatewayOnly, []), 'account'), gatewayOnly);
    expect(account.values).toEqual([{ value: '9', count: 1 }]);
  });
});
