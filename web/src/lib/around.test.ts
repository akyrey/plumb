import { describe, expect, it } from 'vitest';
import { nearestIndex, prepare, TIMESTAMP } from './results';
import { addFilter, adHocStep, AROUND_MS, current, decodeTrail, encodeTrail, newTrail, openAround, stepRange, INSIGHTS_ROW_LIMIT } from './trail';
import type { ConfigSummary, Filter } from './types';

const cfg = {
  sources: [],
  canonicalFields: { request_id: { type: 'string', paths: { gateway: 'requestId' } } },
  requestIdField: 'request_id',
} as unknown as ConfigSummary;

const ctx = { env: 'production', apps: ['orders-api'], range: { kind: 'relative' as const, ms: 3_600_000 } };
const at = Date.parse('2026-12-16T08:15:30Z');
const byRequest: Filter = { field: 'request_id', op: 'eq', values: ['01ABC'] };

describe('openAround', () => {
  const filtered = addFilter(newTrail(ctx, { ...adHocStep(), sources: ['gateway'] }), cfg, byRequest);
  const t = openAround(filtered, at);
  const s = current(t);

  it('adds a step with every entry: no filters, no Log Source restriction', () => {
    expect(t.steps).toHaveLength(3);
    expect(t.cursor).toBe(2);
    expect(s.filters).toEqual([]);
    expect(s.sources).toEqual([]);
    expect(s.params).toBeUndefined();
    expect(s.mode).toBe('query');
    expect(s.text).toBe('sort @timestamp desc');
    expect(s.view).toBeUndefined();
  });

  it('keeps the Environment and Apps of the Trail', () => {
    expect(t.ctx).toEqual(ctx);
  });

  it('runs over its own window centred on the entry, anchored at it', () => {
    expect(s.range).toEqual({ kind: 'absolute', start: at - AROUND_MS, end: at + AROUND_MS });
    expect(stepRange(t)).toEqual(s.range);
    expect(s.anchor).toBe(at);
    expect(s.limit).toBe(INSIGHTS_ROW_LIMIT);
    expect(s.label).toMatch(/^Around /);
  });

  it('leaves the filtered step untouched, so going back shows it again', () => {
    expect(t.steps[1]).toEqual(current(filtered));
  });

  it('keeps the anchor and window when narrowing further', () => {
    const next = current(addFilter(t, cfg, { field: 'level', raw: true, op: 'eq', values: ['ERROR'] }));
    expect(next.anchor).toBe(at);
    expect(next.range).toEqual(s.range);
  });

  it('survives a round trip through the URL', () => {
    expect(decodeTrail(encodeTrail(t))).toEqual(t);
  });

  it('rejects a link with a non-numeric anchor', () => {
    const bad = { ...t, steps: t.steps.map((x) => ({ ...x, anchor: 'soon' })) } as unknown as typeof t;
    expect(decodeTrail(encodeTrail(bad))).toBeNull();
  });
});

describe('nearestIndex', () => {
  const rows = prepare(
    ['2026-12-16 08:16:00.000', '2026-12-16 08:15:31.000', '2026-12-16 08:15:29.500', '2026-12-16 08:15:00.000'].map((ts) => ({ [TIMESTAMP]: ts })),
  );

  it('finds the row closest in time to the anchor', () => {
    expect(nearestIndex(rows, at)).toBe(2);
  });

  it('is null when no row has a timestamp', () => {
    expect(nearestIndex(prepare([{ count: '3' }]), at)).toBeNull();
    expect(nearestIndex([], at)).toBeNull();
  });
});
