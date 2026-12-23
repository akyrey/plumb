import { describe, expect, it } from 'vitest';
import { completeAt, type CompletionContext } from './insightsComplete';
import type { ConfigSummary } from './types';

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [
    { name: 'access', match: {}, defaultColumns: ['request.uri'] },
    { name: 'gateway', match: {} },
  ],
  canonicalFields: {
    request_id: { type: 'string', label: 'Request', paths: { access: 'resp_headers.X-Request-Id.0', gateway: 'requestId' } },
    account: { type: 'int', label: 'Account', paths: { gateway: 'accountId' } },
  },
  guardrails: { defaultRangeMs: 1, confirmRangeOverMs: 1, requestSetCap: 1 },
  queries: [],
  requestIdField: 'request_id',
};
const ctx: CompletionContext = { cfg, sources: [], params: [], rows: [] };

/** Completes at the ^ in q. */
function at(q: string, over: Partial<CompletionContext> = {}, explicit = false) {
  const pos = q.indexOf('^');
  return completeAt(q.replace('^', ''), pos, { ...ctx, ...over }, explicit);
}
const labels = (c: ReturnType<typeof at>) => c?.options.map((o) => o.label) ?? [];

describe('completeAt', () => {
  it('offers only commands where a command starts', () => {
    expect(labels(at('fil^'))).toContain('filterIndex');
    expect(labels(at('filter a = 1\n| st^'))).toContain('stats');
    expect(labels(at('fil^'))).not.toContain('accountId');
  });

  it('offers fields, functions and keywords inside a command', () => {
    const c = at('filter acc^');
    expect(c?.from).toBe(7);
    expect(labels(c)).toEqual(expect.arrayContaining(['accountId', '@timestamp', 'request.uri', 'ispresent', 'and']));
  });

  it('quotes paths Insights cannot read bare', () => {
    expect(at('filter res^')?.options.find((o) => o.label.startsWith('resp_headers'))?.apply).toBe('`resp_headers.X-Request-Id.0`');
  });

  it('keeps to the fields of the selected Log Sources', () => {
    expect(labels(at('filter a^', { sources: ['access'] }))).not.toContain('accountId');
  });

  it('offers aliases defined earlier and fields seen in the results', () => {
    const rows = [{ '@message': '{"ctx":{"user":"x"}}', 'count(*)': '1' }];
    const found = labels(at('stats count(*) as errors by route\n| sort er^', { rows }));
    expect(found).toEqual(expect.arrayContaining(['errors', 'ctx.user']));
    expect(found).not.toContain('count(*)');
  });

  it('completes variables, closing the braces once', () => {
    const params = [{ name: 'min_status', type: 'int' as const }];
    expect(at('filter {{^', { params })?.options.map((o) => o.apply)).toEqual(['min_status}}', 'request_id}}', 'account}}']);
    expect(at('filter {{ac^}}')?.options.map((o) => o.apply)).toContain('account');
  });

  it('stays quiet in literals, comments, numbers and after a finished word', () => {
    for (const q of ['filter a = "fi^', '# fi^', 'filter a like /fi^', 'limit 10^', 'filter^', 'filter ^']) expect(at(q), q).toBeNull();
    expect(at('filter ^', {}, true)).not.toBeNull();
  });
});
