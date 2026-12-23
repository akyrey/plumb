import { describe, expect, it } from 'vitest';
import { lintQuery } from './insightsLint';

const messages = (q: string) => lintQuery(q).map((p) => `${p.severity}: ${p.message}`);

describe('lintQuery', () => {
  it('accepts every example Saved Query', () => {
    const files = import.meta.glob<string>('../../../examples/team-config/queries/*.yaml', { query: '?raw', import: 'default', eager: true });
    expect(Object.keys(files).length).toBeGreaterThan(0);
    for (const [file, yaml] of Object.entries(files)) {
      const text = /^query: \|\n((?: {2}.*\n|\n)+)/m.exec(yaml)?.[1];
      expect(text, file).toBeTruthy();
      expect(lintQuery(text!), file).toEqual([]);
    }
  });

  it('accepts an empty query and nested calls', () => {
    expect(lintQuery('')).toEqual([]);
    expect(lintQuery('stats sum(if(status >= 500, 1, 0)) as e, pct(latency, 95) by bin(5m)')).toEqual([]);
  });

  it('warns about unknown commands and functions, with the likely name', () => {
    expect(messages('fitler a = 1')).toEqual(['warning: “fitler” is not a command plumb knows. Did you mean “filter”?']);
    expect(messages('stats cuont(*)')).toEqual(['warning: “cuont” is not a function plumb knows. Did you mean “count”?']);
  });

  it('points at what is never closed', () => {
    expect(lintQuery('filter (a = 1')).toMatchObject([{ from: 7, to: 8, severity: 'error' }]);
    expect(lintQuery('filter a = 1)')).toMatchObject([{ from: 12, to: 13, severity: 'error' }]);
    expect(lintQuery('filter a = "x')).toMatchObject([{ from: 11, to: 13, severity: 'error' }]);
    expect(messages('filter {{a')).toEqual(['error: Variables are written {{name}}.']);
  });

  it('warns about ==', () => {
    expect(lintQuery('filter a == 1')).toMatchObject([{ from: 9, to: 11, severity: 'warning' }]);
  });
});
