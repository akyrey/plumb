import { describe, expect, it } from 'vitest';
import type { ConfigSummary, HistoryEntry, SavedQuery, SavedTrail } from './types';
import { paletteItems, valueKind, type PaletteSources } from './palette';

const query = (id: string, name: string, tags: string[] = []): SavedQuery => ({
  id,
  name,
  tags,
  query: 'fields @message',
  params: [],
});

const cfg: ConfigSummary = {
  dir: '/x',
  region: 'eu-west-1',
  sources: [],
  canonicalFields: {
    request_id: { type: 'string', label: 'Request', paths: { gateway: 'requestId' } },
    account: { type: 'int', label: 'Account', paths: { gateway: 'accountId' } },
    status: { type: 'int', label: 'Status', paths: { gateway: 'status' } },
    user: { type: 'string', label: 'User', paths: { access: 'user_id' } },
    execution_context: { type: 'enum', label: 'Execution Context', values: ['WEB', 'TASK'], paths: { application: 'ctx.kind' } },
    http_method: { type: 'string', paths: { gateway: 'method' } },
    route: { type: 'string', paths: { gateway: 'route' } },
    endpoint: { type: 'string', label: 'Endpoint', composite: ['http_method', 'route'] },
  },
  guardrails: { defaultRangeMs: 3_600_000, confirmRangeOverMs: 0, requestSetCap: 200 },
  queries: [query('errors-by-endpoint', 'Server errors by endpoint', ['errors']), query('account-activity', 'Account activity', ['accounts'])],
  requestIdField: 'request_id',
  timeline: { jobs: { id: 'context.job_id', start: { equals: { message: 'job.started' } }, end: { equals: { message: 'job.completed' } } } },
  board: { name: 'Endpoint health', source: 'gateway', latency: { path: 'Latency', unit: 'ms' }, thresholds: {}, endpointColumns: ['method', 'route'] },
};

const trail: SavedTrail = { id: 1, createdAt: '2026-12-01T10:00:00Z', name: 'Checkout outage', trail: 'v1.trail' };
const hist: HistoryEntry = { id: 7, createdAt: '2026-12-18T09:00:00Z', environment: 'production', title: 'Account activity', query: 'q', trail: 'v1.hist' };

const sources = (over: Partial<PaletteSources> = {}): PaletteSources => ({
  cfg,
  favourites: [],
  trails: [trail],
  history: [hist],
  ...over,
});

const UUID = '9f1c2b7e-1a2b-4c3d-8e9f-0a1b2c3d4e5f';

describe('valueKind', () => {
  it('recognises UUIDs, integers and other single tokens', () => {
    expect(valueKind(UUID)).toBe('uuid');
    expect(valueKind(UUID.toUpperCase())).toBe('uuid');
    expect(valueKind('35')).toBe('int');
    expect(valueKind('-3')).toBe('int');
    expect(valueKind('abc-123')).toBe('text');
  });

  it('is null for empty input, input with spaces, and very long input', () => {
    expect(valueKind('')).toBeNull();
    expect(valueKind('   ')).toBeNull();
    expect(valueKind('account activity')).toBeNull();
    expect(valueKind('x'.repeat(300))).toBeNull();
  });
});

describe('paletteItems with no input', () => {
  it('lists views, then Saved Queries, Trails and History, and nothing to find', () => {
    const items = paletteItems('', sources());
    const groups = [...new Set(items.map((i) => i.group))];
    expect(groups).toEqual(['Views', 'Saved Queries', 'Trails', 'History']);
    expect(items.some((i) => i.action.kind === 'find')).toBe(false);
  });

  it('offers the board and the Jobs explorer only when they are configured', () => {
    const views = (s: PaletteSources) => paletteItems('', s).filter((i) => i.group === 'Views').map((i) => i.action);
    expect(views(sources())).toEqual([
      { kind: 'view', view: 'blank' },
      { kind: 'view', view: 'board' },
      { kind: 'view', view: 'jobs' },
    ]);
    const bare = { ...cfg, board: undefined, timeline: undefined };
    expect(views(sources({ cfg: bare }))).toEqual([{ kind: 'view', view: 'blank' }]);
  });

  it('puts favourite Saved Queries first', () => {
    const items = paletteItems('', sources({ favourites: ['account-activity'] })).filter((i) => i.group === 'Saved Queries');
    expect(items.map((i) => i.label)).toEqual(['Account activity', 'Server errors by endpoint']);
  });
});

describe('paletteItems searching by name', () => {
  it('matches every word against names, ids and tags, ignoring case', () => {
    const labels = paletteItems('errors END', sources()).map((i) => i.label);
    expect(labels).toContain('Server errors by endpoint');
    expect(labels).not.toContain('Account activity');
  });

  it('finds Trails and History entries, opening their encoded Trail', () => {
    const items = paletteItems('checkout', sources());
    expect(items.find((i) => i.group === 'Trails')?.action).toEqual({ kind: 'trail', encoded: 'v1.trail' });
    const h = paletteItems('production', sources()).find((i) => i.group === 'History');
    expect(h?.action).toEqual({ kind: 'trail', encoded: 'v1.hist' });
  });

  it('opens a Saved Query by id', () => {
    const item = paletteItems('account activity', sources()).find((i) => i.group === 'Saved Queries');
    expect(item?.action).toEqual({ kind: 'saved', queryId: 'account-activity' });
  });

  it('caps each group', () => {
    const many = Array.from({ length: 30 }, (_, i) => ({ ...hist, id: i, title: `Run ${i}` }));
    expect(paletteItems('run', sources({ history: many })).filter((i) => i.group === 'History')).toHaveLength(8);
  });
});

describe('paletteItems finding a pasted value', () => {
  it('opens a UUID as a Request Timeline first, then as a Job', () => {
    const items = paletteItems(UUID, sources());
    expect(items[0]).toMatchObject({
      group: 'Find',
      label: `Timeline of Request ${UUID}`,
      action: { kind: 'find', timeline: true, filter: { field: 'request_id', op: 'eq', values: [UUID] } },
    });
    expect(items[1]).toMatchObject({
      label: `Entries of Job ${UUID}`,
      action: { kind: 'find', timeline: false, filter: { field: 'context.job_id', raw: true, op: 'eq', values: [UUID] } },
    });
  });

  it('trims the value', () => {
    expect(paletteItems(`  ${UUID}\n`, sources())[0].label).toBe(`Timeline of Request ${UUID}`);
  });

  it('offers integer fields first for a number, by label, and never for text', () => {
    const num = paletteItems('35', sources()).filter((i) => i.group === 'Find').map((i) => i.label);
    expect(num.slice(0, 2)).toEqual(['Account = 35', 'Status = 35']);
    const text = paletteItems('alice', sources()).filter((i) => i.group === 'Find').map((i) => i.label);
    expect(text).not.toContain('Account = alice');
    expect(text).toContain('User = alice');
  });

  it('puts what to find first for UUIDs and numbers, last for other words', () => {
    expect(paletteItems('35', sources())[0].group).toBe('Find');
    const words = paletteItems('account', sources());
    expect(words[0].group).not.toBe('Find');
    expect(words.at(-1)?.group).toBe('Find');
  });

  it('offers an enum field only for one of its values, in its own spelling', () => {
    const items = paletteItems('task', sources()).filter((i) => i.group === 'Find');
    expect(items.find((i) => i.label === 'Execution Context = TASK')?.action).toMatchObject({
      filter: { field: 'execution_context', values: ['TASK'] },
    });
    expect(paletteItems('other', sources()).some((i) => i.label.startsWith('Execution Context'))).toBe(false);
  });

  it('skips composite fields and fields without paths', () => {
    const labels = paletteItems('GET', sources()).map((i) => i.label);
    expect(labels.some((l) => l.startsWith('Endpoint'))).toBe(false);
  });

  it('offers no Job when timeline.jobs is not configured', () => {
    const items = paletteItems(UUID, sources({ cfg: { ...cfg, timeline: undefined } }));
    expect(items.some((i) => i.label.startsWith('Entries of Job'))).toBe(false);
  });
});

describe('paletteItems opening a profile', () => {
  const withProfiles: ConfigSummary = {
    ...cfg,
    canonicalFields: { ...cfg.canonicalFields, api_key: { type: 'string', label: 'API key', paths: { gateway: 'apiKeyId' } } },
    profiles: { source: 'gateway', fields: ['account', 'api_key'], exceptionSources: {}, endpointColumns: ['http_method', 'route'] },
  };
  const find = (input: string) => paletteItems(input, sources({ cfg: withProfiles })).filter((i) => i.group === 'Find');

  it('offers an Account profile for a number, after the integer fields', () => {
    const items = find('35');
    expect(items.map((i) => i.label).slice(0, 3)).toEqual(['Account = 35', 'Status = 35', 'Profile of Account 35']);
    expect(items[2]).toMatchObject({ action: { kind: 'profile', field: 'account', value: '35' }, hint: 'Account profile in a new tab' });
    expect(items.some((i) => i.label === 'Profile of API key 35')).toBe(false);
  });

  it('offers an API key profile for text, after the string fields', () => {
    const labels = find('acme').map((i) => i.label);
    expect(labels.at(-1)).toBe('Profile of API key acme');
    expect(labels).not.toContain('Profile of Account acme');
  });

  it('offers no profile for a UUID, or without profiles', () => {
    expect(find(UUID).some((i) => i.action.kind === 'profile')).toBe(false);
    expect(paletteItems('35', sources()).some((i) => i.action.kind === 'profile')).toBe(false);
  });
});
