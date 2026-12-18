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
} from './facets';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: {} },
    { name: 'usage', match: {} },
    { name: 'application', match: {} },
  ],
  canonicalFields: {
    request_id: { type: 'string', paths: { access: 'resp_headers.X-Request-Id.0', usage: 'requestId', application: 'extra.request_id' } },
    tenant: { type: 'int', label: 'Tenant', paths: { usage: 'TenantId', application: 'extra.tenantId' } },
    http_method: { type: 'string', paths: { access: 'request.method', usage: 'method' } },
    route: { type: 'string', paths: { usage: 'route' } },
    endpoint: { type: 'string', label: 'Endpoint', composite: ['http_method', 'route'] },
    status: { type: 'int', label: 'Status', paths: { access: 'status', usage: 'status' } },
  },
  guardrails: { defaultRangeMs: 3600000, confirmRangeOverMs: 0, requestSetCap: 200 },
  queries: [],
  requestIdField: 'request_id',
};

function row(source: string, entry: Record<string, unknown>): Row {
  return { '@timestamp': '2026-12-11 10:00:00.000', '@source': source, '@message': JSON.stringify(entry) };
}

const rows = prepare([
  row('usage', { TenantId: '35', method: 'GET', route: 'api.v1.orders.index', status: 200 }),
  row('usage', { TenantId: '35', method: 'POST', route: 'api.v1.orders.store', status: 500 }),
  row('application', { extra: { tenantId: 35 }, level_name: 'ERROR' }),
  row('application', { extra: { tenantId: 7 }, level_name: 'INFO' }),
  row('access', { request: { method: 'GET' }, status: 200 }),
]);

const spec = (specs: FacetSpec[], key: string) => specs.find((s) => s.key === key)!;

describe('facetSpecs', () => {
  it('offers Canonical Fields, except the request id and the parts of a composite field', () => {
    const keys = facetSpecs(cfg, rows, []).map((s) => s.key);
    expect(keys).toContain('tenant');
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
    const noLevel = facetSpecs(cfg, prepare([row('usage', { status: 200 })]), []);
    expect(noLevel.some((s) => s.label === 'Level')).toBe(false);
  });

  it('falls back to a numeric level when there is no level_name', () => {
    const specs = facetSpecs(cfg, prepare([row('application', { level: 400 })]), []);
    expect(spec(specs, 'level')).toMatchObject({ field: 'level', label: 'Level' });
  });

  it('appends raw paths the user added, without duplicating existing facets', () => {
    const specs = facetSpecs(cfg, rows, ['extra.clientId', 'level_name']);
    expect(specs.at(-1)).toMatchObject({ key: 'extra.clientId', kind: 'raw', field: 'extra.clientId', removable: true });
    expect(specs.filter((s) => s.key === 'level_name')).toHaveLength(1);
  });
});

describe('facetValue', () => {
  const specs = facetSpecs(cfg, rows, []);

  it('reads a Canonical Field through the path of the row’s Log Source', () => {
    expect(facetValue(cfg, spec(specs, 'tenant'), rows[0])).toBe('35');
    expect(facetValue(cfg, spec(specs, 'tenant'), rows[3])).toBe('7');
    expect(facetValue(cfg, spec(specs, 'tenant'), rows[4])).toBe('');
  });

  it('joins the parts of a composite field, and is missing when a part is', () => {
    expect(facetValue(cfg, spec(specs, 'endpoint'), rows[1])).toBe('POST api.v1.orders.store');
    expect(facetValue(cfg, spec(specs, 'endpoint'), rows[4])).toBe('');
  });

  it('reads the Log Source and raw paths', () => {
    expect(facetValue(cfg, SOURCE_FACET, rows[2])).toBe('application');
    expect(facetValue(cfg, spec(specs, 'level_name'), rows[2])).toBe('ERROR');
  });
});

describe('computeFacet', () => {
  it('counts values, most frequent first, and the rows missing the field', () => {
    const f = computeFacet(cfg, spec(facetSpecs(cfg, rows, []), 'tenant'), rows);
    expect(f.values).toEqual([
      { value: '35', count: 3 },
      { value: '7', count: 1 },
    ]);
    expect(f.missing).toBe(1);
    expect(f.total).toBe(5);
  });

  it('breaks ties by value so the order is stable', () => {
    const f = computeFacet(cfg, SOURCE_FACET, rows);
    expect(f.values.map((v) => v.value)).toEqual(['application', 'usage', 'access']);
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
