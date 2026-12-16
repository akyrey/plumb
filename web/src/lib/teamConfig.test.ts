import { describe, expect, it } from 'vitest';
import {
  appNames,
  environmentNameProblem,
  environmentNames,
  overrideNames,
  settingsProblems,
  withOverride,
  withoutOverride,
  type TeamSettings,
} from './teamConfig';
import type { Catalog } from './types';

const settings = (): TeamSettings => ({
  region: 'eu-west-1',
  logGroupPattern: '/{env}/services/{app}',
  guardrails: { defaultRange: '1h', confirmRangeOver: '7d', requestSetCap: 200 },
  environments: { production: { danger: true, order: 2 }, legacy: { label: 'Old' } },
  apps: { 'internal-tool': { hidden: true } },
  logSources: [{ name: 'access', match: { present: ['status'] } }],
});

const app = (name: string) => ({ name, label: name, logGroup: '', arn: '' });
const catalog: Catalog = {
  environments: [
    { name: 'staging', label: 'staging', danger: false, apps: [app('orders-api'), app('billing')] },
    { name: 'production', label: 'production', danger: true, apps: [app('orders-api')] },
  ],
};

describe('override names', () => {
  it('lists found names first, then configured-only names sorted', () => {
    expect(overrideNames(['b', 'a', 'b'], { z: {}, a: {}, c: {} })).toEqual(['b', 'a', 'c', 'z']);
  });

  it('copes with no overrides', () => {
    expect(overrideNames(['a'], null)).toEqual(['a']);
  });

  it('lists Environments and Apps from the catalog and the config', () => {
    expect(environmentNames(catalog, settings())).toEqual(['staging', 'production', 'legacy']);
    expect(appNames(catalog, settings())).toEqual(['billing', 'orders-api', 'internal-tool']);
    expect(appNames(undefined, settings())).toEqual(['internal-tool']);
  });
});

describe('withOverride', () => {
  it('patches one override without touching the input', () => {
    const before = settings();
    const after = withOverride(before, 'environments', 'production', { label: 'Prod' });
    expect(after.environments?.production).toEqual({ danger: true, order: 2, label: 'Prod' });
    expect(before.environments?.production).toEqual({ danger: true, order: 2 });
  });

  it('adds an override when there is none', () => {
    const after = withOverride({ ...settings(), apps: null }, 'apps', 'billing', { hidden: true });
    expect(after.apps).toEqual({ billing: { hidden: true } });
  });
});

describe('withoutOverride', () => {
  it('removes one override without touching the input', () => {
    const before = settings();
    const after = withoutOverride(before, 'environments', 'legacy');
    expect(after.environments).toEqual({ production: { danger: true, order: 2 } });
    expect(before.environments?.legacy).toEqual({ label: 'Old' });
  });

  it('copes with no overrides', () => {
    expect(withoutOverride({ ...settings(), environments: null }, 'environments', 'x').environments).toEqual({});
  });
});

describe('environmentNameProblem', () => {
  const names = ['staging', 'production'];

  it('accepts a new log group segment', () => {
    expect(environmentNameProblem('qa', names)).toBeNull();
    expect(environmentNameProblem('eu.prod-2', names)).toBeNull();
  });

  it('rejects empty, duplicate and multi-segment names', () => {
    expect(environmentNameProblem('  ', names)).toMatch(/name/);
    expect(environmentNameProblem('staging', names)).toMatch(/already/);
    expect(environmentNameProblem('eu/prod', names)).toMatch(/letters/);
    expect(environmentNameProblem('my env', names)).toMatch(/letters/);
  });
});

describe('settingsProblems', () => {
  it('accepts valid settings', () => {
    expect(settingsProblems(settings())).toEqual([]);
    expect(settingsProblems({ ...settings(), region: '' })).toEqual([]);
  });

  it('reports a pattern without both placeholders', () => {
    expect(settingsProblems({ ...settings(), logGroupPattern: '/{env}/x' })[0]).toMatch(/\{env\} and \{app\}/);
    expect(settingsProblems({ ...settings(), logGroupPattern: '/{env}/{app}/{app}' })).toHaveLength(1);
  });

  it('reports bad durations, region and cap', () => {
    const s = settings();
    const problems = settingsProblems({
      ...s,
      region: 'Europe',
      guardrails: { defaultRange: 'an hour', confirmRangeOver: '1h30m', requestSetCap: 5000 },
    });
    expect(problems).toHaveLength(3);
    expect(problems.join(' ')).toMatch(/Europe/);
    expect(problems.join(' ')).toMatch(/an hour/);
    expect(problems.join(' ')).toMatch(/1 to 1000/);
  });
});
