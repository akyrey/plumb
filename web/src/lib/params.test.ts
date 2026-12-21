import { describe, expect, it } from 'vitest';
import type { CanonicalField, Param } from './types';
import { fieldForName, guessParam, kindOf, kindOptions, placeholderNames, reconcileParams, upsertParam, valuesFor, withKind } from './params';

const fields: Record<string, CanonicalField> = {
  account: { label: 'Account', type: 'string', paths: { gateway: 'account_id' } },
  request: { label: 'Request', type: 'string', paths: { access: 'requestId' } },
  status: { type: 'int', paths: { access: 'status' } },
};

describe('placeholderNames', () => {
  it('returns distinct names in order of first appearance', () => {
    expect(placeholderNames('filter {{ account }} and x = {{b}} | filter {{account}}')).toEqual(['account', 'b']);
  });

  it('ignores text that is not a valid placeholder', () => {
    expect(placeholderNames('filter {{1abc}} and {{}} and {single}')).toEqual([]);
  });
});

describe('fieldForName', () => {
  it.each([
    ['account', 'account'],
    ['Account', 'account'],
    ['account_id', 'account'],
    ['account_id', 'account'],
    ['request_id', 'request'],
  ])('matches %s to the %s Canonical Field', (name, field) => {
    expect(fieldForName(name, fields)).toBe(field);
  });

  it('returns undefined when no Canonical Field matches', () => {
    expect(fieldForName('customer', fields)).toBeUndefined();
  });
});

describe('guessParam', () => {
  it('guesses a Canonical Field from the name', () => {
    expect(guessParam('account_id', fields)).toEqual({ name: 'account_id', field: 'account' });
  });

  it('guesses a number from names like min_x and x_ms', () => {
    expect(guessParam('min_latency', fields)).toEqual({ name: 'min_latency', type: 'int' });
    expect(guessParam('duration_ms', fields)).toEqual({ name: 'duration_ms', type: 'int' });
  });

  it('falls back to text', () => {
    expect(guessParam('customer', fields)).toEqual({ name: 'customer', type: 'string' });
  });
});

describe('reconcileParams', () => {
  it('keeps declared params, guesses new ones and drops unused ones', () => {
    const declared: Param[] = [
      { name: 'account', label: 'Account ID', field: 'account', required: true },
      { name: 'gone', type: 'string' },
    ];
    expect(reconcileParams('filter {{account}} and route = {{route}}', declared, fields)).toEqual([
      declared[0],
      { name: 'route', type: 'string' },
    ]);
  });

  it('returns no params for text without placeholders', () => {
    expect(reconcileParams('stats count(*)', [{ name: 'x' }], fields)).toEqual([]);
  });
});

describe('kinds', () => {
  it('reports a field param as field:<name> and a plain one by type', () => {
    expect(kindOf({ name: 'a', field: 'account' })).toBe('field:account');
    expect(kindOf({ name: 'a', type: 'int' })).toBe('int');
    expect(kindOf({ name: 'a' })).toBe('string');
  });

  it('offers plain types and every Canonical Field', () => {
    const kinds = kindOptions({ name: 'a' }, fields).map((o) => o.kind);
    expect(kinds).toEqual(['string', 'int', 'field:account', 'field:request', 'field:status']);
  });

  it('offers enum only to a param that already has values', () => {
    const kinds = kindOptions({ name: 'a', type: 'enum', values: ['x'] }, fields).map((o) => o.kind);
    expect(kinds).toContain('enum');
  });

  it('switches a field param to a number, keeping label and default', () => {
    const p: Param = { name: 'a', label: 'A', field: 'account', default: '5' };
    expect(withKind(p, 'int')).toEqual({ name: 'a', label: 'A', type: 'int', default: '5' });
  });

  it('switches a plain param to a field and drops its enum values', () => {
    const p: Param = { name: 'a', type: 'enum', values: ['x'] };
    expect(withKind(p, 'field:request')).toEqual({ name: 'a', field: 'request' });
  });

  it('returns the same param when the kind does not change', () => {
    const p: Param = { name: 'a', type: 'int' };
    expect(withKind(p, 'int')).toBe(p);
  });
});

describe('upsertParam', () => {
  it('replaces a param by name without touching the input', () => {
    const params: Param[] = [{ name: 'a' }, { name: 'b' }];
    const next = upsertParam(params, { name: 'a', type: 'int' });
    expect(next).toEqual([{ name: 'a', type: 'int' }, { name: 'b' }]);
    expect(params[0]).toEqual({ name: 'a' });
  });

  it('adds a param that is not there yet', () => {
    expect(upsertParam([{ name: 'a' }], { name: 'b' })).toEqual([{ name: 'a' }, { name: 'b' }]);
  });
});

describe('valuesFor', () => {
  it('keeps only the values of the given params', () => {
    expect(valuesFor([{ name: 'a' }, { name: 'c' }], { a: '1', b: '2' })).toEqual({ a: '1' });
  });
});
