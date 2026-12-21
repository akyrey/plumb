import { describe, expect, it } from 'vitest';
import type { ConfigSummary, Row } from './types';
import {
  defaultPatternField,
  groupByPattern,
  isPatternResult,
  patternEntries,
  patternFieldOptions,
  patternRegex,
  patternRows,
  patternSegments,
} from './patterns';
import { adHocStep, current, decodeTrail, encodeTrail, entriesPrefix, newTrail, type Step } from './trail';

const cfg = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: { prefix: { logger: 'http.log.access' } }, defaultColumns: ['request.method', 'status'] },
    { name: 'gateway', match: { equals: { type: 'api_gateway' } }, defaultColumns: ['route'] },
    { name: 'application', match: { present: ['level_name'] }, defaultColumns: ['level_name', 'message', 'ctx.kind'] },
  ],
  canonicalFields: {},
  guardrails: { defaultRangeMs: 3_600_000, confirmRangeOverMs: 86_400_000, requestSetCap: 500 },
  queries: [],
  requestIdField: 'request_id',
} as ConfigSummary;

const ctx = { env: 'staging', apps: ['orders'], range: { kind: 'relative' as const, ms: 3_600_000 } };

describe('patternRegex', () => {
  it('turns <*> tokens into lazy wildcards and anchors the template', () => {
    expect(patternRegex('User <*> logged in')).toBe('^\\s*User\\s+.*?\\s+logged\\s+in\\s*$');
  });

  it('escapes regex metacharacters and the literal delimiter', () => {
    expect(patternRegex('a.b*c+d?(e)[f]{g}|h^i$j\\k/l')).toBe(
      '^\\s*a\\.b\\*c\\+d\\?\\(e\\)\\[f\\]\\{g\\}\\|h\\^i\\$j\\\\k\\/l\\s*$',
    );
  });

  it('treats typed tokens such as <Time-1> and <Token-2> as wildcards too', () => {
    expect(patternRegex('<Time-1> took <Token-2>ms')).toBe('^\\s*.*?\\s+took\\s+.*?ms\\s*$');
  });

  it('keeps angle brackets that are not tokens literal', () => {
    expect(patternRegex('<div> <*>')).toBe('^\\s*<div>\\s+.*?\\s*$');
  });

  it('matches the lines the template came from, and not others', () => {
    const re = new RegExp(patternRegex('Order <*> paid in <*> ms (card)'));
    expect(re.test('Order 8f2c-11 paid in 120 ms (card)')).toBe(true);
    expect(re.test('Order 8f2c-11 paid in 120 ms (card)\n')).toBe(true);
    expect(re.test('Order 8f2c-11 refunded in 120 ms (card)')).toBe(false);
    expect(re.test('Order 1 paid in 2 ms (cardX)')).toBe(false);
  });

  it('rejects an empty template', () => {
    expect(() => patternRegex('   ')).toThrow(/empty/);
  });
});

describe('patternSegments', () => {
  it('splits a template into literal text and tokens', () => {
    expect(patternSegments('id <*> at <Time-1>')).toEqual([
      { text: 'id ', token: false },
      { text: '<*>', token: true },
      { text: ' at ', token: false },
      { text: '<Time-1>', token: true },
    ]);
  });
});

describe('pattern field', () => {
  it('offers @message plus the message columns of the Log Sources in scope', () => {
    expect(patternFieldOptions(cfg, [])).toEqual(['@message', 'message']);
    expect(patternFieldOptions(cfg, ['access'])).toEqual(['@message']);
  });

  it('defaults to the application message for Application-only steps, else @message', () => {
    expect(defaultPatternField(cfg, ['application'])).toBe('message');
    expect(defaultPatternField(cfg, [])).toBe('@message');
    expect(defaultPatternField(cfg, ['application', 'access'])).toBe('@message');
  });
});

describe('groupByPattern', () => {
  it('appends pattern to the step’s filtering prefix, most frequent first', () => {
    const base: Step = { ...adHocStep('filter level >= 400\n| fields @timestamp, message\n| sort @timestamp desc'), sources: ['application'] };
    const t = groupByPattern(newTrail(ctx, base), 'message');
    const s = current(t);
    expect(t.steps).toHaveLength(2);
    expect(s.text).toBe('filter level >= 400\n| pattern message\n| sort @sampleCount desc');
    expect(s.pattern).toBe('message');
    expect(s.mode).toBe('query');
    expect(s.label).toBe('patterns of message');
    expect(s.sources).toEqual(['application']);
  });

  it('quotes fields that need it', () => {
    const t = groupByPattern(newTrail(ctx, adHocStep()), 'ctx.my-msg');
    expect(current(t).text).toBe('pattern `ctx.my-msg`\n| sort @sampleCount desc');
  });

  it('drops presentation-only step settings', () => {
    const base: Step = { ...adHocStep(), view: 'timeline', anchor: 5, queryId: 'q' };
    const s = current(groupByPattern(newTrail(ctx, base), '@message'));
    expect(s.view).toBeUndefined();
    expect(s.anchor).toBeUndefined();
    expect(s.queryId).toBeUndefined();
  });
});

describe('patternEntries', () => {
  it('lists the entries matching a pattern through a regex filter', () => {
    const base: Step = { ...adHocStep('filter level >= 400\n| sort @timestamp desc'), filters: [{ field: 'account', op: 'eq', values: ['7'] }] };
    let t = groupByPattern(newTrail(ctx, base), 'message');
    t = patternEntries(t, 'Order <*> failed');
    const s = current(t);
    expect(t.steps).toHaveLength(3);
    expect(s.text).toBe('filter level >= 400\n| filter message like /^\\s*Order\\s+.*?\\s+failed\\s*$/\n| sort @timestamp desc');
    expect(s.pattern).toBeUndefined();
    expect(s.filters).toEqual(base.filters);
    expect(s.label).toBe('Order <*> failed → entries');
  });

  it('shortens long templates in the label', () => {
    const t = patternEntries(groupByPattern(newTrail(ctx, adHocStep()), '@message'), 'x'.repeat(80));
    expect(current(t).label).toBe(`${'x'.repeat(40)}… → entries`);
  });

  it('is a no-op outside a pattern step', () => {
    const t = newTrail(ctx, adHocStep());
    expect(patternEntries(t, 'a <*>')).toBe(t);
  });
});

describe('pattern results', () => {
  const rows: Row[] = [
    { '@pattern': 'b <*>', '@sampleCount': '3', '@ratio': '0.3', '@severityLabel': 'INFO' },
    { '@pattern': 'a <*>', '@sampleCount': '7', '@ratio': '0.7', '@severityLabel': 'ERROR' },
    { '@pattern': 'c', '@sampleCount': 'x' },
  ];

  it('recognises pattern rows', () => {
    expect(isPatternResult(rows)).toBe(true);
    expect(isPatternResult([{ '@message': 'x' }])).toBe(false);
    expect(isPatternResult([])).toBe(false);
  });

  it('sorts by count and reads ratio and severity', () => {
    expect(patternRows(rows)).toEqual([
      { index: 1, pattern: 'a <*>', count: 7, ratio: 0.7, severity: 'ERROR' },
      { index: 0, pattern: 'b <*>', count: 3, ratio: 0.3, severity: 'INFO' },
      { index: 2, pattern: 'c', count: 0, ratio: undefined, severity: undefined },
    ]);
  });

  it('derives the ratio from counts when Insights leaves it out', () => {
    const got = patternRows([
      { '@pattern': 'a', '@sampleCount': '1' },
      { '@pattern': 'b', '@sampleCount': '3' },
    ]);
    expect(got.map((r) => r.ratio)).toEqual([0.75, 0.25]);
  });
});

describe('pattern steps in links', () => {
  it('round-trip through the URL', () => {
    const t = groupByPattern(newTrail(ctx, adHocStep()), 'message');
    const back = decodeTrail(encodeTrail(t));
    expect(back).toEqual(t);
    expect(current(back!).pattern).toBe('message');
  });

  it('rejects a pattern that is not a string', () => {
    const t = groupByPattern(newTrail(ctx, adHocStep()), 'message');
    const bad = { ...t, steps: t.steps.map((s) => ({ ...s, pattern: 3 })) } as unknown as typeof t;
    expect(decodeTrail(encodeTrail(bad))).toBeNull();
  });

  it('still opens links made before pattern steps existed', () => {
    // A v1 link from before this feature (no `pattern` key on any step).
    const old = 'v1.' + btoa(JSON.stringify(newTrail(ctx, { ...adHocStep(), id: 'a' }))).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '');
    expect(decodeTrail(old)?.steps[0].pattern).toBeUndefined();
  });
});

describe('entriesPrefix', () => {
  it('stops at a pattern command, like at stats', () => {
    expect(entriesPrefix({ ...adHocStep(), text: 'filter a = 1\n| pattern @message\n| sort @sampleCount desc' })).toBe('filter a = 1\n| ');
  });
});
