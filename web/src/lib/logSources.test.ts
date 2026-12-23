import { describe, expect, it } from 'vitest';
import {
  addedSource,
  draftOf,
  draftsProblems,
  logSourceOf,
  movedSource,
  sourceNameProblem,
  type SourceDraft,
} from './logSources';

const access = {
  name: 'access',
  label: 'Access',
  match: { prefix: { logger: 'http.log.access' }, present: ['status'] },
  defaultColumns: ['status', 'duration'],
};

const draft = (patch: Partial<SourceDraft> = {}): SourceDraft => ({
  ...draftOf({ name: 'jobs', match: { present: ['job_id'] } }, false),
  ...patch,
});

describe('drafts', () => {
  it('round-trips a Log Source', () => {
    expect(logSourceOf(draftOf(access, true))).toEqual(access);
  });

  it('lists conditions as equals, prefix, then present', () => {
    const d = draftOf({ name: 'x', match: { present: ['a'], equals: { t: 'u' }, prefix: { l: 'h' } } }, true);
    expect(d.conditions.map((c) => c.kind)).toEqual(['equals', 'prefix', 'present']);
    expect(d.saved).toBe(true);
  });

  it('round-trips a regex condition', () => {
    const worker = { name: 'worker', match: { regex: { '@message': 'App\\\\Jobs\\\\\\S+ (RUNNING|DONE)' } }, defaultColumns: ['@message'] };
    expect(draftOf(worker, true).conditions).toEqual([{ kind: 'regex', path: '@message', value: worker.match.regex['@message'] }]);
    expect(logSourceOf(draftOf(worker, true))).toEqual(worker);
  });

  it('drops empty label and columns, and trims', () => {
    const out = logSourceOf(draft({ label: '  ', columns: ' a , ,b ' }));
    expect(out).toEqual({ name: 'jobs', match: { present: ['job_id'] }, defaultColumns: ['a', 'b'] });
    expect(logSourceOf(draft()).defaultColumns).toBeUndefined();
  });
});

describe('editing the list', () => {
  it('adds a new, unsaved source with one empty condition', () => {
    const list = addedSource([draft()], 'billing');
    expect(list).toHaveLength(2);
    expect(list[1]).toMatchObject({ name: 'billing', saved: false, conditions: [{ kind: 'equals', path: '', value: '' }] });
  });

  it('moves a source and stops at the ends', () => {
    const list = [draft({ name: 'a' }), draft({ name: 'b' }), draft({ name: 'c' })];
    expect(movedSource(list, 2, -1).map((d) => d.name)).toEqual(['a', 'c', 'b']);
    expect(movedSource(list, 0, -1)).toBe(list);
    expect(movedSource(list, 2, 1)).toBe(list);
  });
});

describe('problems', () => {
  it('checks a new name', () => {
    expect(sourceNameProblem('', [])).toMatch(/Enter/);
    expect(sourceNameProblem('Bad Name', [])).toMatch(/lowercase/);
    expect(sourceNameProblem('jobs', ['jobs'])).toMatch(/already/);
    expect(sourceNameProblem(' jobs-2 ', [])).toBeNull();
  });

  it('needs at least one source', () => {
    expect(draftsProblems([])).toEqual(['Define at least one Log Source.']);
  });

  it('needs a condition with a field on each source', () => {
    expect(draftsProblems([draft({ conditions: [] })])).toEqual(['jobs: add at least one condition.']);
    expect(draftsProblems([draft({ conditions: [{ kind: 'present', path: ' ', value: '' }] })])).toEqual([
      'jobs: every condition needs a field.',
    ]);
  });

  it('needs a value for prefix and refuses repeated fields', () => {
    const prefix = draft({ conditions: [{ kind: 'prefix', path: 'logger', value: '' }] });
    expect(draftsProblems([prefix])).toEqual(['jobs: "starts with" needs a value (logger).']);
    const twice = draft({
      conditions: [
        { kind: 'equals', path: 'type', value: 'a' },
        { kind: 'equals', path: 'type', value: 'b' },
      ],
    });
    expect(draftsProblems([twice])).toEqual(['jobs: type is tested twice with "equals".']);
  });

  it('needs a value for a regex', () => {
    const regex = draft({ conditions: [{ kind: 'regex', path: '@message', value: '' }] });
    expect(draftsProblems([regex])).toEqual(['jobs: "matches regex" needs a value (@message).']);
  });

  it('accepts an empty equals value', () => {
    expect(draftsProblems([draft({ conditions: [{ kind: 'equals', path: 'type', value: '' }] })])).toEqual([]);
  });
});
