// Checks query text while it is typed. Mistakes no Insights query can
// contain are errors; names plumb doesn't know are only warnings, since AWS
// keeps adding commands and functions.

import { COMMANDS, commandSpelling, FUNCTIONS, isKnownFunction, tokenize, type Token } from './insightsSyntax';

export interface Problem {
  from: number;
  to: number;
  severity: 'error' | 'warning';
  message: string;
}

/** Edits between a typo and the name suggested for it. */
const MAX_TYPO_DISTANCE = 2;

/** Levenshtein distance between two short names. */
function distance(a: string, b: string): number {
  let row = Array.from({ length: b.length + 1 }, (_, i) => i);
  for (let i = 1; i <= a.length; i++) {
    const next = [i];
    for (let j = 1; j <= b.length; j++) {
      next.push(Math.min(row[j] + 1, next[j - 1] + 1, row[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1)));
    }
    row = next;
  }
  return row[b.length];
}

function suggestion(name: string, known: string[]): string {
  const best = known
    .map((k) => ({ k, d: distance(name.toLowerCase(), k.toLowerCase()) }))
    .filter(({ k, d }) => d <= MAX_TYPO_DISTANCE && d < k.length)
    .toSorted((a, b) => a.d - b.d)[0];
  return best ? ` Did you mean “${best.k}”?` : '';
}

function unclosed(t: Token): string {
  if (t.type === 'variable') return 'Variables are written {{name}}.';
  if (t.type === 'regex') return 'This regex is never closed: add a “/”.';
  return `This ${t.type === 'field' ? 'field name' : 'text'} is never closed: add a ${t.text[0]}`;
}

function tokenProblem(t: Token): Problem | null {
  const at = { from: t.from, to: t.to };
  if (t.open) return { ...at, severity: 'error', message: unclosed(t) };
  if (t.type === 'command' && !Object.hasOwn(COMMANDS, t.text.toLowerCase())) {
    const names = Object.keys(COMMANDS).map(commandSpelling);
    return { ...at, severity: 'warning', message: `“${t.text}” is not a command plumb knows.${suggestion(t.text, names)}` };
  }
  if (t.type === 'function' && !isKnownFunction(t.text)) {
    return { ...at, severity: 'warning', message: `“${t.text}” is not a function plumb knows.${suggestion(t.text, Object.keys(FUNCTIONS))}` };
  }
  if (t.text === '==') return { ...at, severity: 'warning', message: 'Insights compares with a single “=”.' };
  return null;
}

function parenProblems(tokens: Token[]): Problem[] {
  const problems: Problem[] = [];
  let opened: Token[] = [];
  for (const t of tokens) {
    if (t.type !== 'punctuation') continue;
    if (t.text === '(') opened = [...opened, t];
    if (t.text !== ')') continue;
    if (!opened.length) problems.push({ from: t.from, to: t.to, severity: 'error', message: 'This “)” closes nothing.' });
    opened = opened.slice(0, -1);
  }
  return [...problems, ...opened.map((t): Problem => ({ from: t.from, to: t.to, severity: 'error', message: 'This “(” is never closed.' }))];
}

/** The problems of a query, in text order. */
export function lintQuery(text: string): Problem[] {
  const tokens = tokenize(text);
  const own = tokens.map(tokenProblem).filter((p) => p !== null);
  return [...own, ...parenProblems(tokens)].toSorted((a, b) => a.from - b.from);
}
