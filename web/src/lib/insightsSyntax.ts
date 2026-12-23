// A small tokenizer for Logs Insights query text, shared by the query
// editor's colors, lint and completion. It never rejects anything: the
// authoritative reading is Insights' own, after the Go compiler.

export type TokenType =
  | 'command'
  | 'keyword'
  | 'function'
  | 'field'
  | 'variable'
  | 'string'
  | 'regex'
  | 'number'
  | 'comment'
  | 'operator'
  | 'pipe'
  | 'punctuation';

export interface Token {
  type: TokenType;
  from: number;
  to: number;
  text: string;
  /** A string, `field`, /regex/ or {{variable}} that is never closed. */
  open?: boolean;
}

/** Commands and what they do, from the CloudWatch Logs Insights QL reference. */
export const COMMANDS: Record<string, string> = {
  accum: 'running total of a field',
  addtotals: 'add totals of numeric fields',
  anomaly: 'find unusual patterns',
  appendcols: 'add columns from another query',
  autoregress: 'copy values from earlier rows',
  cidrlookup: 'look an IP up by its network',
  countfrequent: 'count the most frequent values',
  dedup: 'drop duplicate rows',
  diff: 'compare with the previous period',
  display: 'choose the columns shown',
  estimate: 'estimate what the query costs',
  expand: 'one row per list element',
  fields: 'choose or compute fields',
  filldown: 'fill empty values from earlier rows',
  fillmissing: 'fill gaps in a time series',
  filter: 'keep matching entries',
  filterindex: 'keep entries through a field index',
  join: 'join with another query',
  limit: 'maximum rows returned',
  logcompare: 'compare two time ranges',
  lookup: 'add fields from a lookup table',
  outlier: 'handle outlying values',
  parse: 'extract fields from text',
  pattern: 'group entries by message pattern',
  relevantfields: 'find the fields that matter',
  sessionize: 'group entries into sessions',
  sort: 'order the rows',
  source: 'choose the log groups',
  stats: 'aggregate entries',
  unmask: 'show masked data',
  unnest: 'flatten a list',
  where: 'keep matching rows',
};

/** How commands are written when they are not all lowercase. */
const COMMAND_SPELLING: Record<string, string> = { countfrequent: 'countFrequent', filterindex: 'filterIndex', source: 'SOURCE' };

export function commandSpelling(name: string): string {
  return COMMAND_SPELLING[name] ?? name;
}

export const KEYWORDS = ['and', 'or', 'not', 'like', 'in', 'as', 'by', 'asc', 'desc'] as const;

/** Functions with their arguments, from the same reference. */
export const FUNCTIONS: Record<string, string> = {
  avg: '(field)',
  count: '(*)',
  count_distinct: '(field)',
  countDistinct: '(field)',
  max: '(field)',
  min: '(field)',
  pct: '(field, percent)',
  percentile: '(field, percent)',
  stddev: '(field)',
  sum: '(field)',
  values: '(field)',
  collect_values: '(field)',
  variance: '(field)',
  topk: '(k, field)',
  earliest: '(field)',
  latest: '(field)',
  sortsFirst: '(field)',
  sortsLast: '(field)',
  bin: '(period)',
  datefloor: '(timestamp, period)',
  dateceil: '(timestamp, period)',
  fromMillis: '(field)',
  toMillis: '(timestamp)',
  now: '()',
  parseDate: '(field, format)',
  formatDate: '(timestamp, format)',
  strftime: '(timestamp, format)',
  ispresent: '(field)',
  coalesce: '(field, …)',
  case: '(condition, value, …)',
  if: '(condition, then, else)',
  isNumeric: '(field)',
  messageSize: '(field)',
  queryStartTime: '()',
  queryEndTime: '()',
  queryTimeRange: '()',
  abs: '(number)',
  ceil: '(number)',
  floor: '(number)',
  greatest: '(number, …)',
  least: '(number, …)',
  log: '(number)',
  round: '(number)',
  sqrt: '(number)',
  haversine: '(lat1, lon1, lat2, lon2)',
  toNumber: '(field)',
  toInt: '(field)',
  toLong: '(field)',
  toDouble: '(field)',
  isempty: '(field)',
  isblank: '(field)',
  concat: '(text, …)',
  ltrim: '(text)',
  rtrim: '(text)',
  trim: '(text)',
  strlen: '(text)',
  toupper: '(text)',
  tolower: '(text)',
  substr: '(text, start, length)',
  replace: '(field, search, replacement)',
  regexReplace: '(field, pattern, replacement)',
  strcontains: '(text, search)',
  startsWith: '(text, search)',
  endsWith: '(text, search)',
  urlencode: '(text)',
  urldecode: '(text)',
  base64encode: '(text)',
  base64decode: '(text)',
  split: '(text, delimiter)',
  hexToAscii: '(text)',
  hexToDec: '(text)',
  decToHex: '(number)',
  jsonParse: '(field)',
  jsonStringify: '(field)',
  jsonArraySize: '(field)',
  jsonArrayContains: '(field, value)',
  isValidIp: '(field)',
  isValidIpV4: '(field)',
  isValidIpV6: '(field)',
  isIpInSubnet: '(field, subnet)',
  isIpv4InSubnet: '(field, subnet)',
  isIpv6InSubnet: '(field, subnet)',
  ipv4ToNumber: '(field)',
  isPrivateIP: '(field)',
  isPublicIP: '(field)',
  isReservedIP: '(field)',
};

const FUNCTION_NAMES: ReadonlySet<string> = new Set(Object.keys(FUNCTIONS).map((f) => f.toLowerCase()));
const KEYWORD_NAMES: ReadonlySet<string> = new Set(KEYWORDS);

export function isKnownFunction(name: string): boolean {
  return FUNCTION_NAMES.has(name.toLowerCase());
}

const SPACE_RE = /\s+/y;
const COMMENT_RE = /#[^\n]*/y;
const VARIABLE_RE = /\{\{\s*[A-Za-z_]\w*\s*\}\}/y;
const OPEN_VARIABLE_RE = /\{\{[^\n|}]*\}?/y;
const NUMBER_RE = /\d+(\.\d+)?[A-Za-z]*/y;
const WORD_RE = /[@$A-Za-z_][\w@$]*(\.[\w@$]+)*/y;
const OPERATOR_RE = /=~|==|!=|<=|>=|[=<>+\-*/%^]/y;

function matchAt(re: RegExp, text: string, at: number): string {
  re.lastIndex = at;
  return re.exec(text)?.[0] ?? '';
}

/** The literal opening at `at` with quote, honouring backslash escapes. */
function literal(text: string, at: number, quote: string): { text: string; open: boolean } {
  for (let i = at + 1; i < text.length; i++) {
    if (text[i] === '\\') i++;
    else if (text[i] === quote) return { text: text.slice(at, i + 1), open: false };
  }
  return { text: text.slice(at), open: true };
}

/** Whether a '/' after prev opens a regex rather than dividing. */
function opensRegex(prev: Token | undefined, command: string): boolean {
  if (command === 'parse' || !prev) return true;
  if (prev.type === 'keyword' || prev.text === '=~') return true;
  return prev.text === '(' || prev.text === ',';
}

function wordType(word: string, text: string, end: number, startsCommand: boolean): TokenType {
  if (startsCommand) return 'command';
  if (KEYWORD_NAMES.has(word.toLowerCase())) return 'keyword';
  return /^\s*\(/.test(text.slice(end)) ? 'function' : 'field';
}

/** The tokens of a query, in order; white space is left out. */
export function tokenize(text: string): Token[] {
  const tokens: Token[] = [];
  let prev: Token | undefined; // last token that is not a comment
  let command = '';
  let at = 0;

  const add = (type: TokenType, value: string, open = false) => {
    const token: Token = { type, from: at, to: at + value.length, text: value, ...(open ? { open } : {}) };
    tokens.push(token);
    if (type !== 'comment') prev = token;
    at = token.to;
  };

  while (at < text.length) {
    const space = matchAt(SPACE_RE, text, at);
    if (space) {
      at += space.length;
      continue;
    }
    const c = text[at];
    const startsCommand = !prev || prev.type === 'pipe';
    let m: string;
    if (c === '#') add('comment', matchAt(COMMENT_RE, text, at));
    else if (c === '|') add('pipe', c);
    else if ((m = matchAt(VARIABLE_RE, text, at))) add('variable', m);
    else if ((m = matchAt(OPEN_VARIABLE_RE, text, at))) add('variable', m, true);
    else if (c === '"' || c === "'" || c === '`' || (c === '/' && opensRegex(prev, command))) {
      const lit = literal(text, at, c);
      add(c === '`' ? 'field' : c === '/' ? 'regex' : 'string', lit.text, lit.open);
    } else if ((m = matchAt(NUMBER_RE, text, at))) add('number', m);
    else if ((m = matchAt(WORD_RE, text, at))) {
      if (startsCommand) command = m.toLowerCase();
      add(wordType(m, text, at + m.length, startsCommand), m);
    } else if ((m = matchAt(OPERATOR_RE, text, at))) add('operator', m);
    else add('punctuation', c);
  }
  return tokens;
}
