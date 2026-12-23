import { describe, expect, it } from 'vitest';
import { groupByColumns, hasStats, splitPipeline, quotePath } from './insightsText';
import { lookup, parseMessage, stringify } from './json';
import { describeRange, formatSpan, parseBin, parseInsightsTime, resolve } from './time';
import { aggregateColumns, cellValue, columnLayout, COLUMN_MAX_PX, COLUMN_MIN_PX, entryColumns, gridTemplate, formatBytes, insightsTimestamp, isEntries, prepare, tailRows, toCSV, toJSON } from './results';
import type { ConfigSummary } from './types';

describe('insightsText', () => {
  it('splits pipelines respecting quotes and regexes', () => {
    expect(splitPipeline('filter a = "x|y" | filter m like /a|b/ | sort t')).toEqual(['filter a = "x|y"', 'filter m like /a|b/', 'sort t']);
  });
  it('finds group-by columns of the last stats', () => {
    expect(groupByColumns('stats count(*) as n by method, route | sort n')).toEqual(['method', 'route']);
    expect(groupByColumns('stats count(*) by bin(5m), coalesce(a, b) as x')).toEqual(['bin(5m)', 'x']);
    expect(groupByColumns('stats count(*)')).toEqual([]);
    expect(groupByColumns('fields a')).toEqual([]);
    expect(hasStats('fields a | stats count(*)')).toBe(true);
  });
  it('quotes paths with special characters', () => {
    expect(quotePath('a.b')).toBe('a.b');
    expect(quotePath('X-Request-Id')).toBe('`X-Request-Id`');
  });
});

describe('json', () => {
  it('parses objects and looks up dotted paths with array indexes', () => {
    const e = parseMessage('{"a":{"b":[{"c":1}]}}');
    expect(lookup(e, 'a.b.0.c')).toBe(1);
    expect(lookup(e, 'a.b.x')).toBeUndefined();
    expect(lookup(e, 'a.b.0.c.d')).toBeUndefined();
    expect(parseMessage('[1]')).toBeNull();
    expect(parseMessage('not json')).toBeNull();
    expect(parseMessage('{bad')).toBeNull();
    expect(stringify({ x: 1 })).toBe('{"x":1}');
    expect(stringify(null)).toBe('');
  });
});

describe('time', () => {
  it('parses Insights timestamps as UTC and bins', () => {
    expect(parseInsightsTime('2026-12-11 23:23:13.574')).toBe(Date.UTC(2026, 11, 11, 23, 23, 13, 574));
    expect(parseBin('5m')).toBe(300000);
    expect(parseBin('x')).toBeNaN();
  });
  it('resolves and describes ranges', () => {
    expect(resolve({ kind: 'relative', ms: 1000 }, 5000)).toEqual({ start: 4000, end: 5000 });
    expect(describeRange({ kind: 'relative', ms: 3600000 })).toBe('Last 1h');
    expect(formatSpan(90000)).toBe('90s');
    expect(formatSpan(2 * 86400000)).toBe('2d');
  });
});

const cfg = {
  sources: [
    { name: 'gateway', match: {}, defaultColumns: ['route', 'status'] },
    { name: 'application', match: {}, defaultColumns: ['message', 'status'] },
  ],
} as unknown as ConfigSummary;

describe('results', () => {
  const rows = prepare([
    { '@timestamp': 't1', '@message': '{"route":"a","status":500}', '@source': 'gateway' },
    { '@timestamp': 't2', '@message': '{"message":"boom, \\"bad\\""}', '@source': 'application' },
  ]);
  it('builds entry columns from the sources present', () => {
    expect(isEntries(rows.map((r) => r.raw))).toBe(true);
    expect(entryColumns(cfg, rows)).toEqual(['@timestamp', '@source', 'route', 'status', 'message']);
    expect(entryColumns(cfg, prepare([{ '@message': 'x' }]))).toEqual(['@timestamp', '@source', '@message']);
    expect(cellValue(rows[0], 'status')).toBe('500');
  });
  it('exports CSV with escaping and JSON with parsed entries', () => {
    const csv = toCSV(rows, ['@timestamp', 'message']);
    expect(csv).toBe('@timestamp,message\nt1,\nt2,"boom, ""bad"""\n');
    expect(JSON.parse(toJSON(rows))[0]).toEqual({ '@timestamp': 't1', '@source': 'gateway', route: 'a', status: 500 });
  });
  it('lists aggregate columns and formats bytes', () => {
    expect(aggregateColumns([{ a: '1', b: '2' }, { c: '3' }])).toEqual(['a', 'b', 'c']);
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
  });
});

describe('column layout', () => {
  const rows = prepare([
    { '@timestamp': '2026-12-12 14:13:38.702', level: 'ERROR', id: '01M90G4FMZM7EDRQX5NDT340F3', count: '12', '@message': 'x'.repeat(500) },
    { '@timestamp': '2026-12-12 14:13:39.702', level: 'INFO', id: '01M90G4FMZM7EDRQX5NDT340F4', count: '3.5', '@message': 'short' },
  ]);

  it('sizes columns from their content, within bounds', () => {
    const [ts, level, id, , msg] = columnLayout(rows, ['@timestamp', 'level', 'id', 'count', '@message']);
    expect(level.min).toBe(COLUMN_MIN_PX);
    expect(id.min).toBeGreaterThan(level.min);
    expect(ts.min).toBeLessThan(200);
    expect(msg.min).toBe(COLUMN_MAX_PX);
    expect(msg.grow).toBeGreaterThan(id.grow);
  });

  it('right-aligns columns whose values are all numbers', () => {
    const layout = columnLayout(rows, ['level', 'count']);
    expect(layout.map((c) => c.numeric)).toEqual([false, true]);
    expect(columnLayout(rows, ['level'], () => 'x'.repeat(30))[0].min).toBeGreaterThan(layout[0].min);
    expect(columnLayout(prepare([{ a: '' }]), ['a'])[0].numeric).toBe(false);
  });

  it('builds a grid template', () => {
    expect(gridTemplate([{ min: 80, grow: 1, numeric: false }, { min: 120, grow: 2.5, numeric: true }])).toBe(
      'minmax(80px, 1fr) minmax(120px, 2.5fr)',
    );
  });
});

describe('tailRows', () => {
  it('turns Live Tail events into entry rows with Insights-style timestamps', () => {
    const ms = Date.UTC(2026, 11, 11, 23, 23, 13, 574);
    const rows = tailRows([
      { timestamp: ms, logGroup: '/p/orders', message: '{"status":500,"route":"/x"}', source: 'gateway' },
      { timestamp: ms, logGroup: '/p/orders', message: 'plain text' },
    ]);
    expect(insightsTimestamp(ms)).toBe('2026-12-11 23:23:13.574');
    expect(rows[0].raw['@timestamp']).toBe('2026-12-11 23:23:13.574');
    expect(rows[0].source).toBe('gateway');
    expect(rows[0].entry).toEqual({ status: 500, route: '/x' });
    expect(cellValue(rows[0], 'route')).toBe('/x');
    expect(rows[1].source).toBe('');
    expect(rows[1].entry).toBeNull();
    expect(rows.map((r) => r.index)).toEqual([0, 1]);
    expect(isEntries(rows.map((r) => r.raw))).toBe(true);
  });
});
