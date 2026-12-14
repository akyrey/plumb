import { describe, expect, it } from 'vitest';
import { aliasError, describeSettings, fromForm, MAX_ALIAS_LENGTH, sameSettings, toForm, validateForm, type AwsSettingsForm } from './awsSettings';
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
    const errors = validateForm({ startUrl: 'http://x', ssoRegion: 'moon', accountId: '123', roleName: '', logsRegion: 'mars' });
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

  it('summarises a session, preferring the logs region', () => {
    expect(describeSettings(fromForm(valid))).toBe('123456789012 · ReadOnly · eu-west-1');
    expect(describeSettings(fromForm({ ...valid, logsRegion: 'us-east-1' }))).toBe('123456789012 · ReadOnly · us-east-1');
  });
});
