// Small, tolerant helpers for reading Logs Insights query text in the UI.
// The authoritative compiler lives in Go (internal/query).

/** Splits a query at top-level pipes (quotes, backticks and regexes respected). */
export function splitPipeline(q: string): string[] {
  const cmds: string[] = [];
  let cur = '';
  let quote = '';
  for (let i = 0; i < q.length; i++) {
    const c = q[i];
    if (quote) {
      cur += c;
      if (c === '\\' && i + 1 < q.length) {
        cur += q[++i];
        continue;
      }
      if (c === quote) quote = '';
      continue;
    }
    if (c === '"' || c === "'" || c === '`') quote = c;
    else if (c === '/' && /(\blike|=~|\(|,)\s*$/i.test(cur)) quote = '/';
    else if (c === '|') {
      if (cur.trim()) cmds.push(cur.trim());
      cur = '';
      continue;
    }
    cur += c;
  }
  if (cur.trim()) cmds.push(cur.trim());
  return cmds;
}

export function commandName(cmd: string): string {
  return cmd.trim().split(/\s+/)[0]?.toLowerCase() ?? '';
}

export function hasStats(q: string): boolean {
  return splitPipeline(q).some((c) => commandName(c) === 'stats');
}

/** Commands that turn entries into other rows: stats, and pattern (Message Patterns). */
export const AGGREGATING: ReadonlySet<string> = new Set(['stats', 'pattern']);

/** Whether the query aggregates its entries (stats or pattern) instead of listing them. */
export function isAggregating(q: string): boolean {
  return splitPipeline(q).some((c) => AGGREGATING.has(commandName(c)));
}

/** Splits on commas not inside parentheses or quotes. */
function splitTopLevel(s: string): string[] {
  const out: string[] = [];
  let depth = 0;
  let quote = '';
  let cur = '';
  for (const c of s) {
    if (quote) {
      cur += c;
      if (c === quote) quote = '';
      continue;
    }
    if (c === '"' || c === "'" || c === '`') quote = c;
    if (c === '(') depth++;
    if (c === ')') depth--;
    if (c === ',' && depth === 0) {
      out.push(cur.trim());
      cur = '';
      continue;
    }
    cur += c;
  }
  if (cur.trim()) out.push(cur.trim());
  return out;
}

/**
 * Returns the result column names produced by the group-by clause of the
 * last stats command ("stats count(*) by method, route" -> [method, route]).
 */
export function groupByColumns(q: string): string[] {
  const stats = splitPipeline(q).filter((c) => commandName(c) === 'stats');
  const last = stats[stats.length - 1];
  if (!last) return [];
  const m = /\sby\s+([\s\S]+)$/i.exec(last);
  if (!m) return [];
  return splitTopLevel(m[1]).map((expr) => {
    const alias = /\s+as\s+(\S+)$/i.exec(expr);
    return (alias ? alias[1] : expr).replace(/^`|`$/g, '');
  });
}

export function isBinColumn(col: string): boolean {
  return /^bin\(/i.test(col);
}

/** Quotes a path for Insights when needed (mirrors fields.QuotePath). */
export function quotePath(path: string): string {
  return /^@?[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)*$/.test(path) ? path : '`' + path.replaceAll('`', '') + '`';
}
