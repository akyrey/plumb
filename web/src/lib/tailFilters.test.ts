import { describe, expect, it } from 'vitest';
import type { ConfigSummary, Row } from './types';
import { prepare, SOURCE } from './results';
import { adHocStep, current, newTrail, type Trail } from './trail';
import {
  applyToTrail,
  matchesTailFilters,
  matchingIndexes,
  shownSources,
  tailFilterChips,
  tailFilterFor,
  withShownSources,
  withTailFilter,
  withoutTailFilters,
  type TailFilter,
} from './tailFilters';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: {} },
    { name: 'gateway', label: 'API gateway', match: {} },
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
  return { '@timestamp': '2026-12-11 10:00:00.000', [SOURCE]: source, '@message': JSON.stringify(entry) };
}

const rows = prepare([
  row('gateway', { accountId: 7, method: 'GET', route: 'api.a', status: 200, level_name: 'INFO' }),
  row('application', { ctx: { account_id: 7 }, level_name: 'ERROR' }),
  row('gateway', { accountId: 9, method: 'POST', route: 'api.b', status: 500 }),
  row('access', { request: { method: 'GET' }, status: 404 }),
  row('other', { msg: 'unclassified' }),
]);

const trail = (): Trail =>
  newTrail({ env: 'staging', apps: ['a'], range: { kind: 'relative', ms: 3600000 } } as Trail['ctx'], adHocStep());

describe('tailFilterFor', () => {
  it('uses the Canonical Field behind a raw path of the entry’s Log Source', () => {
    expect(tailFilterFor(cfg, 'accountId', '7', 'eq', 'gateway')).toEqual({ kind: 'canonical', field: 'account', op: 'eq', value: '7' });
  });

  it('keeps a Canonical Field facet by name, composite ones included', () => {
    expect(tailFilterFor(cfg, 'endpoint', 'GET api.a', 'neq')).toEqual({ kind: 'canonical', field: 'endpoint', op: 'neq', value: 'GET api.a' });
  });

  it('keeps a path no Canonical Field reads as a raw path', () => {
    expect(tailFilterFor(cfg, 'level_name', 'ERROR', 'eq', 'application')).toEqual({ kind: 'raw', field: 'level_name', op: 'eq', value: 'ERROR' });
  });

  it('does not use a Canonical Field whose path belongs to another Log Source', () => {
    expect(tailFilterFor(cfg, 'accountId', '7', 'eq', 'access')).toEqual({ kind: 'raw', field: 'accountId', op: 'eq', value: '7' });
  });

  it('makes a Log Source filter from the Log Source facet', () => {
    expect(tailFilterFor(cfg, SOURCE, 'gateway', 'eq')).toEqual({ kind: 'source', field: SOURCE, op: 'eq', value: 'gateway' });
  });
});

describe('withTailFilter / withoutTailFilters', () => {
  const show7 = tailFilterFor(cfg, 'account', '7', 'eq');
  const hide7 = tailFilterFor(cfg, 'account', '7', 'neq');

  it('adds a filter without changing the original list', () => {
    const before: TailFilter[] = [];
    const after = withTailFilter(before, show7);
    expect(after).toEqual([show7]);
    expect(before).toEqual([]);
  });

  it('ignores a duplicate', () => {
    expect(withTailFilter([show7], { ...show7 })).toEqual([show7]);
  });

  it('replaces the opposite filter on the same value', () => {
    expect(withTailFilter([show7], hide7)).toEqual([hide7]);
  });

  it('removes the given filters', () => {
    const hide500 = tailFilterFor(cfg, 'status', '500', 'neq', 'gateway');
    expect(withoutTailFilters([show7, hide500], [{ ...show7 }])).toEqual([hide500]);
  });
});

describe('matchesTailFilters', () => {
  const kept = (filters: TailFilter[]) => matchingIndexes(cfg, filters, rows);

  it('keeps everything without filters', () => {
    expect(kept([])).toEqual([0, 1, 2, 3, 4]);
  });

  it('resolves a Canonical Field per Log Source', () => {
    expect(kept([tailFilterFor(cfg, 'account', '7', 'eq')])).toEqual([0, 1]);
  });

  it('matches a composite Canonical Field', () => {
    expect(kept([tailFilterFor(cfg, 'endpoint', 'POST api.b', 'eq')])).toEqual([2]);
  });

  it('ORs show-only values of one field and ANDs different fields', () => {
    const t7 = tailFilterFor(cfg, 'account', '7', 'eq');
    const t9 = tailFilterFor(cfg, 'account', '9', 'eq');
    expect(kept([t7, t9])).toEqual([0, 1, 2]);
    expect(kept([t7, t9, tailFilterFor(cfg, 'status', '500', 'eq', 'gateway')])).toEqual([2]);
  });

  it('hides entries with a hidden value and keeps those without the field', () => {
    expect(kept([tailFilterFor(cfg, 'account', '7', 'neq')])).toEqual([2, 3, 4]);
  });

  it('matches a raw path', () => {
    expect(kept([tailFilterFor(cfg, 'level_name', 'ERROR', 'eq', 'application')])).toEqual([1]);
  });

  it('never hides entries of no configured Log Source on a Log Source filter, as the picker did', () => {
    expect(kept([tailFilterFor(cfg, SOURCE, 'access', 'eq')])).toEqual([3, 4]);
    expect(kept([tailFilterFor(cfg, SOURCE, 'gateway', 'neq')])).toEqual([1, 3, 4]);
  });

  it('matches one row', () => {
    expect(matchesTailFilters(cfg, [tailFilterFor(cfg, 'account', '9', 'eq')], rows[2])).toBe(true);
    expect(matchesTailFilters(cfg, [tailFilterFor(cfg, 'account', '9', 'eq')], rows[0])).toBe(false);
  });
});

describe('Log Source picker', () => {
  it('shows every source (empty) without Log Source filters', () => {
    expect(shownSources(cfg, [tailFilterFor(cfg, 'account', '7', 'eq')])).toEqual([]);
  });

  it('shows the show-only sources, or all but the hidden ones', () => {
    expect(shownSources(cfg, [tailFilterFor(cfg, SOURCE, 'gateway', 'eq')])).toEqual(['gateway']);
    expect(shownSources(cfg, [tailFilterFor(cfg, SOURCE, 'gateway', 'neq')])).toEqual(['access', 'application']);
  });

  it('replaces only the Log Source filters when the picker changes', () => {
    const account = tailFilterFor(cfg, 'account', '7', 'eq');
    const next = withShownSources([account, tailFilterFor(cfg, SOURCE, 'gateway', 'neq')], ['access', 'gateway']);
    expect(next).toEqual([account, tailFilterFor(cfg, SOURCE, 'access', 'eq'), tailFilterFor(cfg, SOURCE, 'gateway', 'eq')]);
    expect(withShownSources(next, [])).toEqual([account]);
  });
});

describe('tailFilterChips', () => {
  it('groups show-only values per field and lists each hidden value', () => {
    const filters = [
      tailFilterFor(cfg, 'account', '7', 'eq'),
      tailFilterFor(cfg, 'status', '500', 'neq', 'gateway'),
      tailFilterFor(cfg, 'account', '9', 'eq'),
      tailFilterFor(cfg, SOURCE, 'gateway', 'eq'),
    ];
    const chips = tailFilterChips(cfg, filters);
    expect(chips.map((c) => c.label)).toEqual(['Account = 7 or 9', 'Status ≠ 500', 'Log Source = API gateway']);
    expect(chips[0].filters).toEqual([filters[0], filters[2]]);
    const both = tailFilterChips(cfg, withShownSources([], ['access', 'gateway']));
    expect(both.map((c) => c.label)).toEqual(['Log Source = access or API gateway']);
  });
});

describe('applyToTrail', () => {
  it('pushes one step with the filters as Trail filters', () => {
    const t = trail();
    const next = applyToTrail(t, cfg, [
      tailFilterFor(cfg, 'account', '7', 'eq'),
      tailFilterFor(cfg, 'account', '9', 'eq'),
      tailFilterFor(cfg, 'status', '500', 'neq', 'gateway'),
      tailFilterFor(cfg, 'level_name', 'ERROR', 'eq', 'application'),
    ]);
    expect(next.steps).toHaveLength(2);
    expect(current(next).filters).toEqual([
      { field: 'account', op: 'in', values: ['7', '9'] },
      { field: 'status', op: 'neq', values: ['500'] },
      { field: 'level_name', raw: true, op: 'eq', values: ['ERROR'] },
    ]);
    expect(current(next).label).toBe('Account in 2 values, Status ≠ 500, level_name = ERROR');
    expect(t.steps).toHaveLength(1);
  });

  it('turns Log Source filters into the step’s Log Sources', () => {
    const shown = applyToTrail(trail(), cfg, [tailFilterFor(cfg, SOURCE, 'gateway', 'eq'), tailFilterFor(cfg, SOURCE, 'access', 'eq')]);
    expect(current(shown).sources).toEqual(['access', 'gateway']);
    expect(current(shown).filters).toEqual([]);
    const hidden = applyToTrail(trail(), cfg, [tailFilterFor(cfg, SOURCE, 'gateway', 'neq')]);
    expect(current(hidden).sources).toEqual(['access', 'application']);
  });

  it('returns the Trail unchanged when there is nothing to apply or the sources would select nothing', () => {
    const t = trail();
    expect(applyToTrail(t, cfg, [])).toBe(t);
    expect(applyToTrail(t, cfg, [tailFilterFor(cfg, SOURCE, 'gateway', 'eq'), tailFilterFor(cfg, SOURCE, 'gateway', 'neq')])).toBe(t);
  });
});
