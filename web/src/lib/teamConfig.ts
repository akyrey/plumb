// Editing the team config (plumb.yaml) from the UI: the shapes the server
// exchanges and the pure helpers behind the settings form.

import type { LogSource } from './logSources';
import type { Catalog } from './types';

/** The views of the team config dialog. */
export type TeamConfigTab = 'settings' | 'file' | 'source';

export interface EnvironmentOverride {
  label?: string;
  danger?: boolean;
  order?: number;
  /** Leaves the Environment out even when its log groups exist. */
  hidden?: boolean;
}

export interface AppOverride {
  label?: string;
  hidden?: boolean;
}

export interface TeamSettings {
  region: string;
  logGroupPattern: string;
  guardrails: { defaultRange: string; confirmRangeOver: string; requestSetCap: number };
  environments: Record<string, EnvironmentOverride> | null;
  apps: Record<string, AppOverride> | null;
  /** In order: an entry gets the first Log Source whose conditions all hold. */
  logSources: LogSource[] | null;
}

export interface TeamSettingsView {
  path: string;
  version: string;
  settings: TeamSettings;
}

export interface TeamConfigFile {
  path: string;
  version: string;
  text: string;
}

/** Mirrors config.MaxRequestSetCap. */
export const MAX_REQUEST_SET_CAP = 1000;

/** Names to show in the form: those plumb found in AWS, then those only plumb.yaml mentions. */
export function overrideNames(found: string[], configured: Record<string, unknown> | null): string[] {
  const names = [...new Set(found)];
  const extra = Object.keys(configured ?? {})
    .filter((n) => !names.includes(n))
    .toSorted();
  return [...names, ...extra];
}

export function environmentNames(catalog: Catalog | undefined, s: TeamSettings): string[] {
  return overrideNames(catalog?.environments.map((e) => e.name) ?? [], s.environments);
}

/** Every App found in any Environment, in name order. */
export function appNames(catalog: Catalog | undefined, s: TeamSettings): string[] {
  const found = (catalog?.environments ?? []).flatMap((e) => e.apps.map((a) => a.name)).toSorted();
  return overrideNames(found, s.apps);
}

/** Returns settings with one override changed (empty fields are dropped by the server). */
export function withOverride<K extends 'environments' | 'apps'>(
  s: TeamSettings,
  key: K,
  name: string,
  patch: K extends 'environments' ? EnvironmentOverride : AppOverride,
): TeamSettings {
  const current: Record<string, object> = s[key] ?? {};
  return { ...s, [key]: { ...current, [name]: { ...(current[name] ?? {}), ...patch } } };
}

/** Returns settings without one override: the name is removed from plumb.yaml. */
export function withoutOverride(s: TeamSettings, key: 'environments' | 'apps', name: string): TeamSettings {
  const rest = Object.fromEntries(Object.entries(s[key] ?? {}).filter(([n]) => n !== name));
  return { ...s, [key]: rest };
}

/** Mirrors config.envNameRE: what {env} can stand for in a log group name. */
const ENV_NAME = /^[A-Za-z0-9._#-]+$/;

/** Why name cannot be added as an Environment, or null when it can. */
export function environmentNameProblem(name: string, existing: string[]): string | null {
  const n = name.trim();
  if (!n) return 'Enter the name the Environment has in its log group names.';
  if (!ENV_NAME.test(n)) return 'Use letters, digits, . _ - or # only: the name is one part of a log group name.';
  if (existing.includes(n)) return `"${n}" is already listed.`;
  return null;
}

const DURATION = /^\s*(\d+d|(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+)\s*$/;

/** Problems the form can spot before asking the server, which checks everything. */
export function settingsProblems(s: TeamSettings): string[] {
  const out: string[] = [];
  const pattern = s.logGroupPattern;
  if (pattern.split('{env}').length !== 2 || pattern.split('{app}').length !== 2) {
    out.push('The log group pattern must contain {env} and {app} exactly once.');
  }
  if (s.region && !/^[a-z]{2}(-[a-z]+)+-\d+$/.test(s.region)) {
    out.push(`"${s.region}" is not an AWS region, e.g. eu-west-1.`);
  }
  for (const [label, v] of [
    ['Default range', s.guardrails.defaultRange],
    ['Confirm ranges over', s.guardrails.confirmRangeOver],
  ] as const) {
    if (!DURATION.test(v)) out.push(`${label}: "${v}" is not a duration, e.g. 1h, 30m or 7d.`);
  }
  const cap = s.guardrails.requestSetCap;
  if (!Number.isInteger(cap) || cap < 1 || cap > MAX_REQUEST_SET_CAP) {
    out.push(`Request Set cap must be a whole number from 1 to ${MAX_REQUEST_SET_CAP}.`);
  }
  return out;
}
