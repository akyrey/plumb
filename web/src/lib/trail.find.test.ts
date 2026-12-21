import { describe, expect, it } from 'vitest';
import type { ConfigSummary } from './types';
import { DEFAULT_ENTRIES_TEXT, TIMELINE_LIMIT, TIMELINE_TEXT, decodeTrail, encodeTrail, findStep, newTrail, timelineEligible } from './trail';

const cfg = {
  canonicalFields: {
    request_id: { type: 'string', label: 'Request', paths: { gateway: 'requestId' } },
    account: { type: 'int', label: 'Account', paths: { gateway: 'accountId' } },
  },
  requestIdField: 'request_id',
} as unknown as ConfigSummary;

const ctx = { env: 'staging', apps: [], range: { kind: 'relative' as const, ms: 3_600_000 } };

describe('findStep', () => {
  it('lists the entries of one value from every Log Source, labelled by its filter', () => {
    const s = findStep(cfg, { field: 'account', op: 'eq', values: ['35'] }, false);
    expect(s).toMatchObject({ label: 'Account = 35', text: DEFAULT_ENTRIES_TEXT, sources: [], mode: 'query' });
    expect(s.filters).toEqual([{ field: 'account', op: 'eq', values: ['35'] }]);
    expect(s.view).toBeUndefined();
    expect(s.range).toBeUndefined();
  });

  it('opens a Request as a Timeline over the Trail range', () => {
    const s = findStep(cfg, { field: 'request_id', op: 'eq', values: ['abc'] }, true);
    expect(s).toMatchObject({ label: 'Timeline · abc', text: TIMELINE_TEXT, view: 'timeline', limit: TIMELINE_LIMIT });
    expect(s.range).toBeUndefined();
    expect(timelineEligible(s, cfg)).toBe(true);
  });

  it('round-trips through a link', () => {
    const t = newTrail(ctx, findStep(cfg, { field: 'context.job_id', raw: true, op: 'eq', values: ['u-1'] }, false));
    expect(decodeTrail(encodeTrail(t))).toEqual(t);
  });
});
