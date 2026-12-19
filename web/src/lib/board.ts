// The Endpoint health board (docs/adr/0006): turning the board query's rows
// into per-Endpoint figures, flagging them against the team's thresholds,
// sorting, sparklines, and the steps a row drills into. Pure functions only.

import type { BoardConfig, ConfigSummary, Filter, Row } from './types';
import { BOARD_SORT_KEYS, DEFAULT_ENTRIES_TEXT, newId, type BoardSortKey, type Step } from './trail';
import { isBinColumn, quotePath } from './insightsText';
import { parseInsightsTime } from './time';

/** Columns of the board queries; mirrors internal/query/board.go. */
export const COL = {
  requests: 'requests',
  errors: 'errors',
  serverErrors: 'server_errors',
  p50: 'p50',
  p95: 'p95',
  p99: 'p99',
} as const;

/** The Canonical Field an Endpoint is filtered by. */
export const ENDPOINT_FIELD = 'endpoint';
/** The Canonical Field holding the HTTP status. */
export const STATUS_FIELD = 'status';
/** First status counted as a server error. */
export const SERVER_ERROR_STATUS = 500;
const MS_PER_S = 1000;
const PERCENT = 100;
/** A sparkline with more points than this is not drawn. */
export const MAX_SPARK_POINTS = 500;

export interface EndpointRow {
  /** "GET api.v1.categories.index": the endpoint Canonical Field's value. */
  endpoint: string;
  /** Values of the endpoint columns (method, route). */
  parts: Record<string, string>;
  requests: number;
  serverErrors: number;
  clientErrors: number;
  serverErrorPct: number;
  clientErrorPct: number;
  /** Latency percentiles in ms; null when no entry had a latency. */
  p50: number | null;
  p95: number | null;
  p99: number | null;
}

export type BoardMetric = Exclude<BoardSortKey, 'endpoint' | 'requests'>;

export interface BoardSort {
  key: BoardSortKey;
  desc: boolean;
}

export const DEFAULT_BOARD_SORT: BoardSort = { key: 'requests', desc: true };

function count(v: string | undefined): number {
  const n = Number(v);
  return v === undefined || v === '' || Number.isNaN(n) ? 0 : n;
}

function latency(v: string | undefined, unit: BoardConfig['latency']['unit']): number | null {
  if (v === undefined || v.trim() === '') return null;
  const n = Number(v);
  if (Number.isNaN(n)) return null;
  return unit === 's' ? n * MS_PER_S : n;
}

function share(part: number, whole: number): number {
  return whole > 0 ? (PERCENT * part) / whole : 0;
}

/** The endpoint Canonical Field's value of a row: its parts joined by a space (D4). */
export function endpointOf(row: Row, board: Pick<BoardConfig, 'endpointColumns'>): string {
  return board.endpointColumns.map((c) => row[c] ?? '').join(' ');
}

export function toEndpointRows(rows: Row[], board: BoardConfig): EndpointRow[] {
  return rows.map((row) => {
    const requests = count(row[COL.requests]);
    const errors = count(row[COL.errors]);
    const serverErrors = count(row[COL.serverErrors]);
    const clientErrors = Math.max(0, errors - serverErrors);
    return {
      endpoint: endpointOf(row, board),
      parts: Object.fromEntries(board.endpointColumns.map((c) => [c, row[c] ?? ''])),
      requests,
      serverErrors,
      clientErrors,
      serverErrorPct: share(serverErrors, requests),
      clientErrorPct: share(clientErrors, requests),
      p50: latency(row[COL.p50], board.latency.unit),
      p95: latency(row[COL.p95], board.latency.unit),
      p99: latency(row[COL.p99], board.latency.unit),
    };
  });
}

/** Each figure of a row with its threshold, in display order. */
function limits(board: BoardConfig): [BoardMetric, number | undefined][] {
  const t = board.thresholds;
  return [
    ['serverErrorPct', t.serverErrorPercent],
    ['clientErrorPct', t.clientErrorPercent],
    ['p50', t.p50Ms],
    ['p95', t.p95Ms],
    ['p99', t.p99Ms],
  ];
}

/** The figures of a row over their threshold; none below minRequests. */
export function breaches(row: EndpointRow, board: BoardConfig): BoardMetric[] {
  if (row.requests < (board.minRequests ?? 0)) return [];
  return limits(board)
    .filter(([key, limit]) => {
      const v = row[key];
      return !!limit && v !== null && v > limit;
    })
    .map(([key]) => key);
}

/** A sorted copy; rows with no value for the key go last either way. */
export function sortEndpoints(rows: EndpointRow[], sort: BoardSort): EndpointRow[] {
  const dir = sort.desc ? -1 : 1;
  return rows.toSorted((a, b) => {
    if (sort.key === 'endpoint') return dir * a.endpoint.localeCompare(b.endpoint);
    const x = a[sort.key];
    const y = b[sort.key];
    if (x === null || y === null) return x === y ? 0 : x === null ? 1 : -1;
    return dir * (x - y) || a.endpoint.localeCompare(b.endpoint);
  });
}

export function formatBoardSort(s: BoardSort): string {
  return `${s.key}:${s.desc ? 'desc' : 'asc'}`;
}

export function parseBoardSort(s: string | undefined): BoardSort {
  const [key, dir] = (s ?? '').split(':');
  if (!(BOARD_SORT_KEYS as readonly string[]).includes(key) || (dir !== 'asc' && dir !== 'desc')) return DEFAULT_BOARD_SORT;
  return { key: key as BoardSortKey, desc: dir === 'desc' };
}

// ---------------------------------------------------------------- trend

export interface Trend {
  requests: number[];
  serverErrors: number[];
}

/** Per-Endpoint series over range, one point per bin; empty bins are 0. */
export function trendSeries(rows: Row[], board: BoardConfig, binMs: number, range: { start: number; end: number }): Map<string, Trend> {
  const out = new Map<string, Trend>();
  if (!(binMs > 0)) return out;
  const first = Math.floor(range.start / binMs) * binMs;
  const points = Math.ceil((range.end - first) / binMs);
  if (points <= 0 || points > MAX_SPARK_POINTS) return out;
  for (const row of rows) {
    const binCol = Object.keys(row).find(isBinColumn);
    if (!binCol) continue;
    const i = Math.floor((parseInsightsTime(row[binCol]) - first) / binMs);
    if (!(i >= 0 && i < points)) continue;
    const key = endpointOf(row, board);
    const t = out.get(key) ?? { requests: new Array<number>(points).fill(0), serverErrors: new Array<number>(points).fill(0) };
    t.requests[i] += count(row[COL.requests]);
    t.serverErrors[i] += count(row[COL.serverErrors]);
    out.set(key, t);
  }
  return out;
}

/** An SVG path for values in a width × height box, largest value at the top. */
export function sparkPath(values: number[], width: number, height: number): string {
  if (!values.length) return '';
  const max = Math.max(...values);
  const step = values.length > 1 ? width / (values.length - 1) : 0;
  const round = (n: number) => Math.round(n * 10) / 10;
  return values.map((v, i) => `${i ? 'L' : 'M'}${round(i * step)},${round(max > 0 ? height - (v / max) * height : height)}`).join('');
}

// ---------------------------------------------------------------- running

/**
 * Whether a board waits for an explicit Run instead of running on its own:
 * on a dangerous Environment (production) over more than the default range.
 */
export function needsManualRun(danger: boolean, spanMs: number, defaultRangeMs: number): boolean {
  return danger && spanMs > defaultRangeMs;
}

// ---------------------------------------------------------------- steps

export function boardStep(board: BoardConfig): Step {
  return { id: newId(), label: board.name, text: '', sources: [board.source], filters: [], mode: 'board' };
}

function endpointFilter(row: EndpointRow): Filter {
  return { field: ENDPOINT_FIELD, op: 'eq', values: [row.endpoint] };
}

/** Every entry of one Endpoint in the board's Log Source. */
export function endpointEntriesStep(board: BoardConfig, row: EndpointRow): Step {
  return { id: newId(), label: row.endpoint, text: DEFAULT_ENTRIES_TEXT, sources: [board.source], filters: [endpointFilter(row)], mode: 'query' };
}

/** One Endpoint's failing (5xx) entries: the step a Request Set of them is collected from. */
export function failingRequestsStep(cfg: ConfigSummary, board: BoardConfig, row: EndpointRow): Step {
  const status = cfg.canonicalFields[STATUS_FIELD]?.paths?.[board.source] ?? STATUS_FIELD;
  return {
    ...endpointEntriesStep(board, row),
    label: `${row.endpoint} · 5xx`,
    text: `filter ${quotePath(status)} >= ${SERVER_ERROR_STATUS}\n| ${DEFAULT_ENTRIES_TEXT}`,
  };
}
