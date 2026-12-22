import { describe, expect, it } from 'vitest';
import { accountLabel, aliasError, describeSettings, hasRole, fromForm, MAX_ALIAS_LENGTH, sameSettings, toForm, validateForm, type AwsSettingsForm } from './awsSettings';
import type { AwsSession } from './types';

const valid: AwsSettingsForm = {
  startUrl: 'https://my-org.awsapps.com/start',
  ssoRegion: 'eu-west-1',
  accountId: '123456789012',
  roleName: 'ReadOnly',
  logsRegion: '',
};

describe('awsSettings', () => {
  it('accepts a complete form and leaves the logs region optional', () => {
    expect(validateForm(valid)).toEqual({});
    expect(validateForm({ ...valid, logsRegion: 'us-east-1' })).toEqual({});
  });

  it('flags each invalid input', () => {
    const errors = validateForm({ startUrl: 'http://x', ssoRegion: 'moon', accountId: '123', roleName: 'Read Only', logsRegion: 'mars' });
    expect(Object.keys(errors).sort()).toEqual(['accountId', 'logsRegion', 'roleName', 'ssoRegion', 'startUrl']);
  });

  it('trims values and omits an empty logs region', () => {
    const s = fromForm({ ...valid, startUrl: '  https://my-org.awsapps.com/start ', roleName: ' Admin ' });
    expect(s).toEqual({ sso: { startUrl: 'https://my-org.awsapps.com/start', region: 'eu-west-1', accountId: '123456789012', roleName: 'Admin' } });
    expect(validateForm({ ...valid, accountId: ' 123456789012 ' })).toEqual({});
  });

  it('round-trips through the form', () => {
    const s = { sso: { startUrl: 'https://a.awsapps.com/start', region: 'eu-west-1', accountId: '123456789012', roleName: 'R' }, region: 'us-east-1' };
    expect(fromForm(toForm(s))).toEqual(s);
    expect(toForm(undefined)).toEqual({ startUrl: '', ssoRegion: '', accountId: '', roleName: '', logsRegion: '' });
  });

  it('compares settings treating a missing logs region as empty', () => {
    const a = fromForm(valid);
    expect(sameSettings(a, { ...a, region: '' })).toBe(true);
    expect(sameSettings(a, { ...a, region: 'us-east-1' })).toBe(false);
  });

  it('checks session aliases', () => {
    const sessions: AwsSession[] = [
      { id: 'a', alias: 'Staging', settings: fromForm(valid) },
      { id: 'team', alias: 'Team (plumb.yaml)', settings: fromForm(valid), readOnly: true },
    ];
    expect(aliasError('Prod', sessions)).toBe('');
    expect(aliasError('  ', sessions)).toMatch(/name/);
    expect(aliasError('x'.repeat(MAX_ALIAS_LENGTH + 1), sessions)).toMatch(/At most/);
    expect(aliasError('team (PLUMB.yaml)', sessions)).toMatch(/reserved/);
    expect(aliasError('staging', sessions)).toMatch(/already exists/);
    expect(aliasError('staging', sessions, 'a')).toBe('');
  });

  it('leaves account and role optional, to choose after signing in', () => {
    const later = { ...valid, accountId: '', roleName: '' };
    expect(validateForm(later)).toEqual({});
    expect(hasRole(fromForm(later))).toBe(false);
    expect(hasRole(fromForm({ ...later, accountId: '123456789012' }))).toBe(false);
    expect(hasRole(fromForm(valid))).toBe(true);
    expect(describeSettings(fromForm(later))).toBe('account and role chosen after sign-in · eu-west-1');
  });

  it('labels accounts by name and id', () => {
    expect(accountLabel({ id: '123456789012', name: 'staging' })).toBe('staging (123456789012)');
    expect(accountLabel({ id: '123456789012', name: '' })).toBe('123456789012');
  });

  it('summarises a session, preferring the logs region', () => {
    expect(describeSettings(fromForm(valid))).toBe('123456789012 · ReadOnly · eu-west-1');
    expect(describeSettings(fromForm({ ...valid, logsRegion: 'us-east-1' }))).toBe('123456789012 · ReadOnly · us-east-1');
  });
});
