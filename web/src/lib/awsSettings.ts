// Pure helpers for the AWS settings dialog. The server validates again:
// these checks only give feedback before saving.

import type { AwsAccount, AwsSession, AwsSettings } from './types';

/** Regions offered in the pickers; any other valid region can be typed. */
export const AWS_REGIONS = [
  'us-east-1', 'us-east-2', 'us-west-1', 'us-west-2',
  'ca-central-1', 'sa-east-1',
  'eu-west-1', 'eu-west-2', 'eu-west-3', 'eu-central-1', 'eu-central-2',
  'eu-south-1', 'eu-south-2', 'eu-north-1',
  'me-south-1', 'me-central-1', 'il-central-1', 'af-south-1',
  'ap-south-1', 'ap-south-2', 'ap-east-1', 'ap-northeast-1', 'ap-northeast-2', 'ap-northeast-3',
  'ap-southeast-1', 'ap-southeast-2', 'ap-southeast-3', 'ap-southeast-4',
] as const;

/** Flat form state, one string per input. */
export interface AwsSettingsForm {
  startUrl: string;
  ssoRegion: string;
  accountId: string;
  roleName: string;
  logsRegion: string;
}

export type AwsSettingsErrors = Partial<Record<keyof AwsSettingsForm, string>>;

const REGION_RE = /^[a-z]{2}(-[a-z]+)+-[0-9]+$/;
const ACCOUNT_RE = /^[0-9]{12}$/;
const ROLE_RE = /^[A-Za-z0-9+=,.@_-]{1,64}$/;

export function toForm(s: AwsSettings | undefined): AwsSettingsForm {
  return {
    startUrl: s?.sso.startUrl ?? '',
    ssoRegion: s?.sso.region ?? '',
    accountId: s?.sso.accountId ?? '',
    roleName: s?.sso.roleName ?? '',
    logsRegion: s?.region ?? '',
  };
}

export function fromForm(f: AwsSettingsForm): AwsSettings {
  const region = f.logsRegion.trim();
  return {
    sso: {
      startUrl: f.startUrl.trim(),
      region: f.ssoRegion.trim(),
      accountId: f.accountId.trim(),
      roleName: f.roleName.trim(),
    },
    ...(region ? { region } : {}),
  };
}

function isHttpsURL(s: string): boolean {
  try {
    const u = new URL(s);
    return u.protocol === 'https:' && u.host !== '';
  } catch {
    return false;
  }
}

/** Returns a message per invalid input; empty when the form can be saved. */
export function validateForm(f: AwsSettingsForm): AwsSettingsErrors {
  const s = fromForm(f);
  const errors: AwsSettingsErrors = {};
  if (!isHttpsURL(s.sso.startUrl)) errors.startUrl = 'An https URL, e.g. https://my-org.awsapps.com/start';
  if (!REGION_RE.test(s.sso.region)) errors.ssoRegion = 'An AWS region, e.g. eu-west-1';
  // Account and role may stay empty: they are then chosen after signing in.
  if (s.sso.accountId && !ACCOUNT_RE.test(s.sso.accountId)) errors.accountId = 'A 12-digit AWS account id, or empty to choose after signing in';
  if (s.sso.roleName && !ROLE_RE.test(s.sso.roleName)) errors.roleName = 'The name of a permission set, or empty to choose after signing in';
  if (s.region && !REGION_RE.test(s.region)) errors.logsRegion = 'An AWS region, or empty to use the SSO region';
  return errors;
}

/** Mirrors awsx.MaxAliasLength and awsx.TeamSessionAlias. */
export const MAX_ALIAS_LENGTH = 64;
export const TEAM_SESSION_ALIAS = 'Team (plumb.yaml)';

/** Checks a session alias against the other sessions; '' when valid. */
export function aliasError(alias: string, sessions: AwsSession[], ownId?: string): string {
  const a = alias.trim();
  if (!a) return 'Give the session a name';
  if ([...a].length > MAX_ALIAS_LENGTH) return `At most ${MAX_ALIAS_LENGTH} characters`;
  if (a.toLowerCase() === TEAM_SESSION_ALIAS.toLowerCase()) return 'This name is reserved for plumb.yaml';
  const clash = sessions.find((s) => s.id !== ownId && s.alias.toLowerCase() === a.toLowerCase());
  return clash ? `A session named "${clash.alias}" already exists` : '';
}

/** One-line summary of where a session signs in. */
export function describeSettings(s: AwsSettings): string {
  const region = s.region || s.sso.region;
  if (!hasRole(s)) return `account and role chosen after sign-in · ${region}`;
  return `${s.sso.accountId} · ${s.sso.roleName} · ${region}`;
}

/** True when both the account and the role are set. */
export function hasRole(s: AwsSettings): boolean {
  return !!s.sso.accountId && !!s.sso.roleName;
}

/** How an account is shown in the role chooser. */
export function accountLabel(a: AwsAccount): string {
  return a.name ? `${a.name} (${a.id})` : a.id;
}

export function sameSettings(a: AwsSettings, b: AwsSettings): boolean {
  return (
    a.sso.startUrl === b.sso.startUrl &&
    a.sso.region === b.sso.region &&
    a.sso.accountId === b.sso.accountId &&
    a.sso.roleName === b.sso.roleName &&
    (a.region ?? '') === (b.region ?? '')
  );
}
