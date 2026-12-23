// What the query editor offers to complete at the cursor.

import type { ConfigSummary, Param, Row } from './types';
import { quotePath } from './insightsText';
import { isScalar, parseMessage } from './json';
import { COMMANDS, commandSpelling, FUNCTIONS, KEYWORDS, tokenize } from './insightsSyntax';

export interface Suggestion {
  label: string;
  /** Inserted instead of label. */
  apply?: string;
  detail?: string;
  kind: 'command' | 'keyword' | 'function' | 'field' | 'variable';
  /** Higher first among equally good matches. */
  boost?: number;
}

export interface Completion {
  /** Where the completed word starts. */
  from: number;
  options: Suggestion[];
}

export interface CompletionContext {
  cfg: ConfigSummary;
  /** The step's Log Sources; empty means all. */
  sources: string[];
  params: Param[];
  /** Rows on screen, whose fields are offered too. */
  rows: Row[];
}

const SYSTEM_FIELDS = ['@timestamp', '@message', '@log', '@logStream', '@ingestionTime', '@entity'];
/** Entries read for field names: enough to see the common ones, few enough to be instant. */
const SAMPLED_ROWS = 50;
const MAX_DEPTH = 6;
const FIELD_BOOST = 1;

const WORD_BEFORE_RE = /[@\w.]*$/;
const VARIABLE_BEFORE_RE = /\{\{\s*(\w*)$/;

/** Dotted paths of the scalar values in an entry. */
function scalarPaths(value: unknown, prefix = '', depth = 0): string[] {
  if (isScalar(value)) return prefix ? [prefix] : [];
  if (!value || typeof value !== 'object' || depth >= MAX_DEPTH) return [];
  return Object.entries(value).flatMap(([k, v]) => scalarPaths(v, prefix ? `${prefix}.${k}` : k, depth + 1));
}

function rowFields(rows: Row[]): string[] {
  return rows.slice(0, SAMPLED_ROWS).flatMap((r) => {
    const entry = parseMessage(r['@message']);
    // Result columns such as "count(*)" are expressions, not fields.
    const columns = Object.keys(r).filter((c) => !c.includes('('));
    return entry ? [...columns, ...scalarPaths(entry)] : columns;
  });
}

function fieldSuggestions(text: string, ctx: CompletionContext): Suggestion[] {
  const inScope = (source: string) => !ctx.sources.length || ctx.sources.includes(source);
  const details = new Map<string, string>();
  const offer = (path: string, detail: string) => {
    if (!details.has(path)) details.set(path, detail);
  };
  for (const m of text.matchAll(/\sas\s+([A-Za-z_]\w*)/gi)) offer(m[1], 'defined here');
  for (const [name, f] of Object.entries(ctx.cfg.canonicalFields)) {
    for (const [source, path] of Object.entries(f.paths ?? {})) if (inScope(source)) offer(path, f.label ?? name);
  }
  for (const s of ctx.cfg.sources) {
    if (inScope(s.name)) for (const path of s.defaultColumns ?? []) offer(path, s.label ?? s.name);
  }
  for (const path of SYSTEM_FIELDS) offer(path, 'CloudWatch');
  for (const path of rowFields(ctx.rows)) offer(path, 'in the results');
  return [...details].map(([path, detail]) => ({ label: path, apply: quotePath(path), detail, kind: 'field', boost: FIELD_BOOST }));
}

function variableSuggestions(ctx: CompletionContext, closed: boolean): Suggestion[] {
  const close = closed ? '' : '}}';
  const declared = ctx.params.map((p) => ({ name: p.name, detail: p.label ?? 'variable' }));
  const names = new Set(declared.map((d) => d.name));
  const fields = Object.entries(ctx.cfg.canonicalFields)
    .filter(([name]) => !names.has(name))
    .map(([name, f]) => ({ name, detail: f.label ?? 'Canonical Field' }));
  return [...declared, ...fields].map(({ name, detail }) => ({ label: name, apply: name + close, detail, kind: 'variable' }));
}

const COMMAND_SUGGESTIONS: Suggestion[] = Object.entries(COMMANDS).map(([name, detail]) => ({
  label: commandSpelling(name),
  detail,
  kind: 'command',
}));

const EXPRESSION_SUGGESTIONS: Suggestion[] = [
  ...KEYWORDS.map((label): Suggestion => ({ label, kind: 'keyword' })),
  ...Object.entries(FUNCTIONS).map(([label, detail]): Suggestion => ({ label, apply: `${label}(`, detail, kind: 'function' })),
];

/**
 * What can be completed at pos, or null when nothing can: inside literals
 * and comments, after a finished word, or (unless asked for with the
 * shortcut) before a word is started.
 */
export function completeAt(text: string, pos: number, ctx: CompletionContext, explicit = false): Completion | null {
  const before = text.slice(0, pos);
  const variable = VARIABLE_BEFORE_RE.exec(before);
  if (variable) {
    const closed = /^\w*\s*\}\}/.test(text.slice(pos));
    return { from: pos - variable[1].length, options: variableSuggestions(ctx, closed) };
  }
  const word = WORD_BEFORE_RE.exec(before)![0];
  const from = pos - word.length;
  if ((!word && !explicit) || /^\d/.test(word)) return null;

  const tokens = tokenize(before);
  const last = tokens.at(-1);
  if (last && last.to === pos && (last.open || last.type === 'comment')) return null;

  const previous = tokens.filter((t) => t.type !== 'comment' && t.to <= from).at(-1);
  const startsCommand = !previous || previous.type === 'pipe';
  const options = startsCommand ? COMMAND_SUGGESTIONS : [...fieldSuggestions(before.slice(0, from), ctx), ...EXPRESSION_SUGGESTIONS];
  // A finished word: leave Enter to start a new line.
  if (!explicit && options.some((o) => o.label === word)) return null;
  return { from, options };
}
