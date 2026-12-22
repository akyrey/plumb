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

/** Mirrors config.LogGroupPattern: where plumb finds Apps' log groups. */
export interface LogGroupPattern {
  /** e.g. "/{env}/services/{app}"; without {env} it is shared by every Environment. */
  pattern: string;
  /** Renames the Apps it finds, e.g. "{app}-worker"; empty keeps the name. */
  app?: string;
}

export interface TeamSettings {
  region: string;
  /** In order: a log group belongs to the first pattern that matches it. */
  logGroupPatterns: LogGroupPattern[];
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

const count = (s: string, part: string) => s.split(part).length - 1;

/** Mirrors config.PatternProblems: what is wrong with one log group pattern. */
export function patternProblems(p: LogGroupPattern): string[] {
  const out: string[] = [];
  const s = p.pattern.trim();
  if (!s) out.push('A log group pattern is empty, e.g. /{env}/services/{app}.');
  else if (count(s, '{app}') !== 1 || count(s, '{env}') > 1) {
    out.push(`"${s}" must contain {app} exactly once and {env} at most once.`);
  } else if (count(s, '{') !== count(s, '{app}') + count(s, '{env}')) {
    out.push(`"${s}" may only use the placeholders {env} and {app}.`);
  }
  const app = p.app?.trim() ?? '';
  if (app && (count(app, '{app}') !== 1 || /[{}/]/.test(app.replaceAll('{app}', '')))) {
    out.push(`App name "${app}" must contain {app} exactly once, e.g. {app}-worker, and no other placeholder or /.`);
  }
  return out;
}

/** Problems with the list of patterns as a whole and with each one. */
export function patternsProblems(pats: LogGroupPattern[]): string[] {
  if (!pats.length) return ['Add at least one log group pattern, e.g. /{env}/services/{app}.'];
  const out = pats.flatMap(patternProblems);
  const names = pats.map((p) => p.pattern.trim());
  for (const dup of new Set(names.filter((n, i) => n && names.indexOf(n) !== i))) out.push(`"${dup}" is listed twice.`);
  if (!pats.some((p) => p.pattern.includes('{env}'))) {
    out.push('At least one pattern needs {env}: a pattern without it is shared by the Environments the others find.');
  }
  return out;
}

/** Returns settings with pattern i changed. */
export function withPattern(s: TeamSettings, i: number, patch: Partial<LogGroupPattern>): TeamSettings {
  const next = s.logGroupPatterns.map((p, j) => (j === i ? { ...p, ...patch } : p));
  return { ...s, logGroupPatterns: next.map((p) => (p.app ? p : { pattern: p.pattern })) };
}

/** Returns settings with a new, empty pattern at the end. */
export function withNewPattern(s: TeamSettings): TeamSettings {
  return { ...s, logGroupPatterns: [...s.logGroupPatterns, { pattern: '' }] };
}

/** Returns settings without pattern i. */
export function withoutPattern(s: TeamSettings, i: number): TeamSettings {
  return { ...s, logGroupPatterns: s.logGroupPatterns.filter((_, j) => j !== i) };
}

/** Returns settings with pattern i moved by delta places (-1 up, 1 down); out of range leaves them as they are. */
export function withPatternMoved(s: TeamSettings, i: number, delta: number): TeamSettings {
  const j = i + delta;
  if (i < 0 || j < 0 || i >= s.logGroupPatterns.length || j >= s.logGroupPatterns.length) return s;
  const next = [...s.logGroupPatterns];
  [next[i], next[j]] = [next[j], next[i]];
  return { ...s, logGroupPatterns: next };
}

const DURATION = /^\s*(\d+d|(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+)\s*$/;

/** Problems the form can spot before asking the server, which checks everything. */
export function settingsProblems(s: TeamSettings): string[] {
  const out: string[] = [];
  out.push(...patternsProblems(s.logGroupPatterns));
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
