import { describe, expect, it } from 'vitest';
import { compareTable, defaultSort, formatDelta, formatMetric, formatPct, joinPatterns, joinResults, overlaySeries, sortCompare, type CompareRow } from './compareJoin';

const current = [
  { method: 'GET', route: 'a', errors: '10', p99: '200' },
  { method: 'GET', route: 'b', errors: '3', p99: '50' },
  { method: 'POST', route: 'new', errors: '7', p99: '900' },
];
const baseline = [
  { method: 'GET', route: 'a', errors: '4', p99: '100' },
  { method: 'GET', route: 'b', errors: '3', p99: '' },
  { method: 'DELETE', route: 'gone', errors: '5', p99: '30' },
];

function byKey(rows: CompareRow[], route: string): CompareRow {
  const r = rows.find((x) => x.keys.route === route);
  if (!r) throw new Error(`no row ${route}`);
  return r;
}

describe('joinResults', () => {
  const t = joinResults(current, baseline, ['method', 'route']);

  it('joins on the group-by columns and finds the numeric ones', () => {
    expect(t.keyCols).toEqual(['method', 'route']);
    expect(t.metricCols).toEqual(['errors', 'p99']);
    expect(t.rows).toHaveLength(4);
  });

  it('computes current, baseline, absolute and % change', () => {
    expect(byKey(t.rows, 'a').metrics.errors).toEqual({ current: 10, baseline: 4, delta: 6, pct: 150 });
    expect(byKey(t.rows, 'b').metrics.errors).toEqual({ current: 3, baseline: 3, delta: 0, pct: 0 });
    // An empty value is unknown, not zero.
    expect(byKey(t.rows, 'b').metrics.p99).toEqual({ current: 50, baseline: null, delta: null, pct: null });
  });

  it('marks rows only in the current result new, and only in the baseline gone', () => {
    expect(byKey(t.rows, 'a').status).toBe('both');
    const added = byKey(t.rows, 'new');
    expect(added.status).toBe('new');
    expect(added.metrics.errors).toEqual({ current: 7, baseline: null, delta: 7, pct: null });
    const gone = byKey(t.rows, 'gone');
    expect(gone.status).toBe('gone');
    expect(gone.keys).toEqual({ method: 'DELETE', route: 'gone' });
    expect(gone.metrics.errors).toEqual({ current: null, baseline: 5, delta: -5, pct: -100 });
  });

  it('keeps the rows each side came from', () => {
    expect(byKey(t.rows, 'a').current).toBe(current[0]);
    expect(byKey(t.rows, 'gone').current).toBeUndefined();
    expect(byKey(t.rows, 'gone').baseline).toBe(baseline[2]);
  });

  it('compares a stats without by as one row', () => {
    const one = joinResults([{ n: '8' }], [{ n: '2' }], []);
    expect(one.rows).toEqual([expect.objectContaining({ status: 'both', metrics: { n: { current: 8, baseline: 2, delta: 6, pct: 300 } } })]);
  });

  it('keeps non-numeric columns as information, current value first', () => {
    const j = joinResults([{ route: 'a', n: '1', note: 'x' }], [{ route: 'a', n: '1', note: 'y' }, { route: 'b', n: '2', note: 'z' }], ['route']);
    expect(j.infoCols).toEqual(['note']);
    expect(byKey(j.rows, 'a').info.note).toBe('x');
    expect(byKey(j.rows, 'b').info.note).toBe('z');
  });

  it('follows the field order Insights gave', () => {
    const j = joinResults([{ p99: '1', route: 'a', errors: '2' }], [], ['route'], ['route', 'errors', 'p99']);
    expect(j.metricCols).toEqual(['errors', 'p99']);
  });
});

describe('joinPatterns', () => {
  it('matches patterns on their text, whatever the token numbering, and counts @sampleCount', () => {
    const cur = [
      { '@pattern': 'Timed out after <Number-1> ms', '@sampleCount': '20', '@ratio': '0.2', '@severityLabel': 'WARN' },
      { '@pattern': 'User <*> logged in', '@sampleCount': '80', '@ratio': '0.8', '@severityLabel': 'INFO' },
    ];
    const base = [
      { '@pattern': 'User <Token-3> logged in', '@sampleCount': '50', '@ratio': '0.9' },
      { '@pattern': 'Cache warmed', '@sampleCount': '5', '@ratio': '0.1' },
    ];
    const j = joinPatterns(cur, base);
    expect(j.keyCols).toEqual(['@pattern']);
    expect(j.metricCols).toEqual(['@sampleCount']);
    expect(j.infoCols).toEqual(['@severityLabel']);
    const st = Object.fromEntries(j.rows.map((r) => [r.keys['@pattern'], r.status]));
    expect(st).toEqual({ 'Timed out after <Number-1> ms': 'new', 'User <*> logged in': 'both', 'Cache warmed': 'gone' });
    const user = j.rows.find((r) => r.status === 'both')!;
    expect(user.metrics['@sampleCount']).toEqual({ current: 80, baseline: 50, delta: 30, pct: 60 });
  });
});

describe('sortCompare', () => {
  const t = joinResults(current, baseline, ['method', 'route']);
  const routes = (rows: CompareRow[]) => rows.map((r) => r.keys.route);

  it('puts the biggest change of the first metric first by default', () => {
    expect(defaultSort(t)).toEqual({ col: 'errors', by: 'absDelta', desc: true });
    expect(routes(sortCompare(t.rows, defaultSort(t)))).toEqual(['new', 'a', 'gone', 'b']);
  });

  it('sorts by any metric figure, empty values last both ways', () => {
    expect(routes(sortCompare(t.rows, { col: 'p99', by: 'baseline', desc: true }))).toEqual(['a', 'gone', 'b', 'new']);
    expect(routes(sortCompare(t.rows, { col: 'p99', by: 'baseline', desc: false }))).toEqual(['gone', 'a', 'b', 'new']);
    expect(routes(sortCompare(t.rows, { col: 'errors', by: 'delta', desc: false }))).toEqual(['gone', 'b', 'a', 'new']);
    expect(routes(sortCompare(t.rows, { col: 'errors', by: 'pct', desc: true }))).toEqual(['a', 'b', 'gone', 'new']);
    expect(routes(sortCompare(t.rows, { col: 'errors', by: 'current', desc: true }))).toEqual(['a', 'new', 'b', 'gone']);
  });

  it('sorts by a key column, numbers numerically', () => {
    expect(routes(sortCompare(t.rows, { col: 'route', by: 'key', desc: false }))).toEqual(['a', 'b', 'gone', 'new']);
    const n = joinResults([{ s: '500', c: '1' }, { s: '42', c: '1' }], [], ['s']);
    expect(sortCompare(n.rows, { col: 's', by: 'key', desc: false }).map((r) => r.keys.s)).toEqual(['42', '500']);
  });

  it('sorts by status, new then gone then the rest', () => {
    expect(sortCompare(t.rows, { col: '', by: 'status', desc: true }).map((r) => r.status)).toEqual(['new', 'gone', 'both', 'both']);
  });

  it('does not change its input', () => {
    const before = routes(t.rows);
    sortCompare(t.rows, { col: 'route', by: 'key', desc: true });
    expect(routes(t.rows)).toEqual(before);
  });
});

describe('overlaySeries', () => {
  const MIN = 60;
  const series = { xs: [1000 * MIN, 1005 * MIN], series: [{ label: 'errors', values: [1, 2] as (number | null)[] }] };

  it('shifts the baseline onto the current range and adds it as a series per column', () => {
    const rows = [
      { 'bin(5m)': new Date(940 * MIN * 1000).toISOString().replace('T', ' ').slice(0, 23), errors: '7' },
      { 'bin(5m)': new Date(945 * MIN * 1000).toISOString().replace('T', ' ').slice(0, 23), errors: '9' },
    ];
    const out = overlaySeries(series, rows, 'bin(5m)', 60 * MIN * 1000);
    expect(out.xs).toEqual([1000 * MIN, 1005 * MIN]);
    expect(out.series).toEqual([
      { label: 'errors', values: [1, 2] },
      { label: 'errors (baseline)', values: [7, 9], baseline: true },
    ]);
  });

  it('adds bins only the baseline has, with gaps in the current series', () => {
    const rows = [{ 'bin(5m)': new Date(950 * MIN * 1000).toISOString().replace('T', ' ').slice(0, 23), errors: '3' }];
    const out = overlaySeries(series, rows, 'bin(5m)', 60 * MIN * 1000);
    expect(out.xs).toEqual([1000 * MIN, 1005 * MIN, 1010 * MIN]);
    expect(out.series[0].values).toEqual([1, 2, null]);
    expect(out.series[1].values).toEqual([null, null, 3]);
  });

  it('snaps a baseline that does not fall on a bin boundary onto the nearest bin', () => {
    const rows = [{ 'bin(5m)': new Date(940 * MIN * 1000).toISOString().replace('T', ' ').slice(0, 23), errors: '7' }];
    // Shifted by 61 minutes it lands at 1001m; with 5m bins it belongs to the 1000m bin.
    const out = overlaySeries(series, rows, 'bin(5m)', 61 * MIN * 1000, 5 * MIN * 1000);
    expect(out.xs).toEqual([1000 * MIN, 1005 * MIN]);
    expect(out.series[1].values).toEqual([7, null]);
  });
});

describe('compareTable', () => {
  it('joins grouped rows on the step’s group-by columns, in Insights’ field order', () => {
    const t = compareTable({ text: 'filter status >= 500 | stats count(*) as errors by method, route' }, current, baseline, ['method', 'route', 'errors', 'p99']);
    expect(t?.keyCols).toEqual(['method', 'route']);
    expect(t?.metricCols).toEqual(['errors', 'p99']);
  });

  it('joins Message Patterns on their text', () => {
    const t = compareTable({ text: 'pattern @message | sort @sampleCount desc', pattern: '@message' }, [{ '@pattern': 'a', '@sampleCount': '1' }], []);
    expect(t?.keyCols).toEqual(['@pattern']);
  });

  it('leaves time series to the chart overlay', () => {
    expect(compareTable({ text: 'stats count(*) by bin(5m)' }, [], [])).toBeNull();
    expect(compareTable({ text: 'stats count(*) by bin(5m), route' }, [], [])).toBeNull();
  });
});

describe('formatting', () => {
  it('signs changes and rounds to two decimals', () => {
    expect(formatDelta(6)).toBe('+6');
    expect(formatDelta(-1234.567)).toBe('−1,234.57');
    expect(formatDelta(0)).toBe('0');
    expect(formatDelta(null)).toBe('');
  });

  it('writes percentages, and new rows as new', () => {
    expect(formatPct({ current: 10, baseline: 4, delta: 6, pct: 150 })).toBe('+150%');
    expect(formatPct({ current: 3, baseline: 4, delta: -1, pct: -25 })).toBe('−25%');
    expect(formatPct({ current: 0.5, baseline: 0.4, delta: 0.1, pct: 25.04 })).toBe('+25%');
    expect(formatPct({ current: 7, baseline: null, delta: 7, pct: null })).toBe('new');
    expect(formatPct({ current: 7, baseline: 0, delta: 7, pct: null })).toBe('new');
    expect(formatPct({ current: null, baseline: null, delta: null, pct: null })).toBe('');
  });

  it('formats plain figures like the table does', () => {
    expect(formatMetric(1234)).toBe('1,234');
    expect(formatMetric(0.12345)).toBe('0.12');
    expect(formatMetric(null)).toBe('');
  });
});
