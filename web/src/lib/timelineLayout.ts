// Geometry of the Request Timeline: rows, tracks, the time scale, axis ticks
// and hit-testing. Pure, so the canvas component only draws what this says.

import type { Attempt, HttpSpan, Tick, Timeline, TimelineRequest } from './timeline';
import { visibleTicks } from './timeline';
import type { TimelineAlign } from './trail';

export interface Geometry {
  width: number;
  /** Width of the label column on the left. */
  gutter: number;
}

export interface Track {
  y: number;
  h: number;
}

export interface RowLayout {
  key: string;
  label: string;
  requestId: string;
  /** Single view: the lane this row draws. */
  lane?: string;
  y: number;
  height: number;
  /** Subtracted from times before scaling: the Request's start when aligned. */
  origin: number;
  tracks: { ticks: Track; http: Track; jobs: Track[] };
}

export interface TimelineLayout {
  mode: 'stacked' | 'single';
  rows: RowLayout[];
  height: number;
  domain: { start: number; end: number };
  x: (t: number) => number;
}

export interface LayoutOptions {
  /** Request ids, in display order. */
  order: string[];
  align: TimelineAlign;
  geometry: Geometry;
}

const PAD = 2;
const TICK_H = 8;
const HTTP_H = 8;
const JOB_H = 7;
const JOB_GAP = 2;
export const LANE_H = 20;
const RIGHT_PAD = 8;
/** Keeps a tick at the very start off the label column's edge. */
const LEFT_PAD = 6;
/** Bars shorter than this are drawn this wide, so a zero-length span stays visible. */
export const MIN_BAR_PX = 3;
const TICK_HIT_PX = 4;
const AXIS_SPACING_PX = 80;

/** Greedy packing: each Job gets the first track free at its start. */
export function packTracks(jobs: Attempt[][]): number[] {
  const ends: number[] = [];
  return jobs.map((attempts) => {
    const start = Math.min(...attempts.map((a) => a.start));
    const end = Math.max(...attempts.map((a) => a.end));
    let track = ends.findIndex((e) => e <= start);
    if (track === -1) track = ends.length;
    ends[track] = end;
    return track;
  });
}

function stackedRow(r: TimelineRequest, y: number, origin: number): RowLayout {
  const tracksOf = packTracks(r.jobs.map((j) => j.attempts));
  const trackCount = tracksOf.length ? Math.max(...tracksOf) + 1 : 0;
  const httpY = y + PAD + TICK_H;
  const jobsY = httpY + HTTP_H + JOB_GAP;
  const height = PAD * 2 + TICK_H + HTTP_H + (trackCount ? JOB_GAP + trackCount * (JOB_H + JOB_GAP) : 0);
  return {
    key: r.id,
    label: r.id,
    requestId: r.id,
    y,
    height,
    origin,
    tracks: {
      ticks: { y: y + PAD, h: TICK_H },
      http: { y: httpY, h: HTTP_H },
      jobs: tracksOf.map((t) => ({ y: jobsY + t * (JOB_H + JOB_GAP), h: JOB_H })),
    },
  };
}

function singleRows(r: TimelineRequest): RowLayout[] {
  return r.lanes.map((lane, i) => {
    const y = i * LANE_H;
    const whole = { y: y + PAD, h: LANE_H - PAD * 2 };
    const jobs = r.jobs.map((j) => (lane.key === `${j.app}|job:${j.id}` ? whole : { y: -1, h: 0 }));
    return { key: lane.key, label: lane.label, requestId: r.id, lane: lane.key, y, height: LANE_H, origin: 0, tracks: { ticks: whole, http: whole, jobs } };
  });
}

export function layoutTimeline(tl: Timeline, opts: LayoutOptions): TimelineLayout {
  const byId = new Map(tl.requests.map((r) => [r.id, r]));
  const ordered = opts.order.map((id) => byId.get(id)).filter((r): r is TimelineRequest => !!r);
  const single = ordered.length === 1;
  const aligned = !single && opts.align === 'aligned';
  let rows: RowLayout[];
  let domain: { start: number; end: number };
  if (single) {
    rows = singleRows(ordered[0]);
    domain = { start: ordered[0].start, end: ordered[0].end };
  } else {
    let y = 0;
    rows = ordered.map((r) => {
      const row = stackedRow(r, y, aligned ? r.start : 0);
      y += row.height;
      return row;
    });
    domain = aligned ? { start: 0, end: Math.max(0, ...ordered.map((r) => r.end - r.start)) } : { start: tl.start, end: tl.end };
  }
  const span = Math.max(1, domain.end - domain.start);
  const left = opts.geometry.gutter + LEFT_PAD;
  const plot = Math.max(1, opts.geometry.width - left - RIGHT_PAD);
  const x = (t: number) => left + ((t - domain.start) / span) * plot;
  const last = rows.at(-1);
  return { mode: single ? 'single' : 'stacked', rows, height: last ? last.y + last.height : 0, domain, x };
}

/** Pixel extent of a span on a row, at least MIN_BAR_PX wide. */
export function barExtent(l: TimelineLayout, row: RowLayout, start: number, end: number): [number, number] {
  const x0 = l.x(start - row.origin);
  return [x0, Math.max(l.x(end - row.origin), x0 + MIN_BAR_PX)];
}

/** Ticks a row draws: its lane's in the single view, all of the Request's when stacked. */
export function rowTicks(r: TimelineRequest, row: RowLayout, minLevel: number): Tick[] {
  const ticks = visibleTicks(r, minLevel);
  return row.lane ? ticks.filter((t) => t.lane === row.lane) : ticks;
}

/** HTTP spans a row draws: all of them when stacked, else those whose lane it is. */
export function rowHttp(r: TimelineRequest, row: RowLayout, httpSource: string | undefined): HttpSpan[] {
  const lane = row.lane;
  if (!lane) return r.http;
  return r.http.filter((s) => httpLane(r, s, httpSource) === lane);
}

/**
 * The lane an HTTP span belongs to: an exact one in its source's lane (WEB
 * when that source carries an execution context), an inferred one in its
 * App's first WEB lane.
 */
function httpLane(r: TimelineRequest, s: HttpSpan, httpSource: string | undefined): string | undefined {
  const keys = r.lanes.filter((l) => l.app === s.app).map((l) => l.key);
  if (!s.exact) return keys.find((k) => k.startsWith(`${s.app}|web:`));
  return [`${s.app}|src:${httpSource}`, `${s.app}|web:${httpSource}`].find((k) => keys.includes(k));
}

export type Hit =
  | { kind: 'label'; requestId: string }
  | { kind: 'tick'; requestId: string; tick: Tick }
  | { kind: 'attempt'; requestId: string; jobId: string; attempt: number }
  | { kind: 'http'; requestId: string; span: HttpSpan };

const within = (v: number, t: Track) => v >= t.y && v <= t.y + t.h;

export function hitTest(l: TimelineLayout, tl: Timeline, px: number, py: number, minLevel: number, httpSource?: string): Hit | null {
  const row = l.rows.find((r) => py >= r.y && py < r.y + r.height);
  if (!row) return null;
  if (px < l.x(l.domain.start) - LEFT_PAD) return { kind: 'label', requestId: row.requestId };
  const r = tl.requests.find((x) => x.id === row.requestId);
  if (!r) return null;
  let best: Tick | null = null;
  let bestDist = TICK_HIT_PX;
  const ticks = within(py, row.tracks.ticks) ? rowTicks(r, row, minLevel) : [];
  for (const t of ticks) {
    const d = Math.abs(l.x(t.t - row.origin) - px);
    if (d <= bestDist) [best, bestDist] = [t, d];
  }
  if (best) return { kind: 'tick', requestId: r.id, tick: best };
  for (const [ji, job] of r.jobs.entries()) {
    if (!within(py, row.tracks.jobs[ji])) continue;
    const ai = job.attempts.findIndex((a) => {
      const [x0, x1] = barExtent(l, row, a.start, a.end);
      return px >= x0 && px <= x1;
    });
    if (ai >= 0) return { kind: 'attempt', requestId: r.id, jobId: job.id, attempt: ai };
  }
  if (within(py, row.tracks.http)) {
    const span = rowHttp(r, row, httpSource).find((s) => {
      const [x0, x1] = barExtent(l, row, s.start, s.end);
      return px >= x0 && px <= x1;
    });
    if (span) return { kind: 'http', requestId: r.id, span };
  }
  return null;
}

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const STEPS = [1, 2, 5, 10, 20, 50, 100, 200, 500, SECOND, 2 * SECOND, 5 * SECOND, 10 * SECOND, 15 * SECOND, 30 * SECOND, MINUTE, 2 * MINUTE, 5 * MINUTE, 10 * MINUTE, 15 * MINUTE, 30 * MINUTE, HOUR, 2 * HOUR, 3 * HOUR, 6 * HOUR, 12 * HOUR, 24 * HOUR];

/** Round tick positions for an axis of `width` px over [start, end]. */
export function axisTicks(start: number, end: number, width: number): number[] {
  const max = Math.max(2, Math.floor(width / AXIS_SPACING_PX));
  const step = STEPS.find((s) => (end - start) / s <= max) ?? STEPS[STEPS.length - 1];
  const out: number[] = [];
  for (let v = Math.ceil(start / step) * step; v <= end; v += step) out.push(v);
  return out;
}

/** A time offset as a short duration: +250ms, +1.5s, +1m30s, +2h1m. */
export function formatOffset(ms: number): string {
  if (ms === 0) return '0';
  const sign = ms < 0 ? '-' : '+';
  const v = Math.abs(ms);
  if (v < SECOND) return `${sign}${Math.round(v)}ms`;
  if (v < MINUTE) return `${sign}${Number((v / SECOND).toFixed(1))}s`;
  if (v < HOUR) {
    const m = Math.floor(v / MINUTE);
    const s = Math.round((v % MINUTE) / SECOND);
    return `${sign}${m}m${s ? `${s}s` : ''}`;
  }
  const h = Math.floor(v / HOUR);
  const m = Math.round((v % HOUR) / MINUTE);
  return `${sign}${h}h${m ? `${m}m` : ''}`;
}

/** A wall-clock axis label (UTC), as precise as the visible span needs. */
export function formatClock(t: number, span: number): string {
  const iso = new Date(t).toISOString();
  if (span >= 24 * HOUR) return `${iso.slice(5, 10)} ${iso.slice(11, 16)}`;
  if (span >= 10 * MINUTE) return iso.slice(11, 16);
  if (span >= 10 * SECOND) return iso.slice(11, 19);
  return iso.slice(11, 23);
}
