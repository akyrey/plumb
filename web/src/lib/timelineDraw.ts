// Draws a laid-out Request Timeline on a 2D canvas. Only rows inside the
// visible band are drawn, so a 200-Request set with 10k ticks stays cheap.

import type { Attempt, Timeline, TimelineRequest } from './timeline';
import { LEVEL_DEBUG, LEVEL_ERROR } from './timeline';
import type { RowLayout, TimelineLayout } from './timelineLayout';
import { axisTicks, barExtent, formatClock, formatOffset, rowHttp, rowTicks } from './timelineLayout';
import { sourceColorClass } from './sourceColors';

export interface Palette {
  text: string;
  muted: string;
  border: string;
  accent: string;
  danger: string;
  warn: string;
  stripe: string;
  source: (name: string) => string;
}

export interface DrawOptions {
  width: number;
  /** Height of the axis strip above the rows. */
  axisH: number;
  /** Scroll offset and height of the visible rows area. */
  viewTop: number;
  viewHeight: number;
  minLevel: number;
  selectedRow: number | null;
  incomplete: Set<string>;
  httpSource?: string;
  aligned: boolean;
  palette: Palette;
}

const FONT = '11px system-ui, sans-serif';
const MONO = '11px ui-monospace, SFMono-Regular, Menlo, monospace';
const HATCH_STEP = 5;
const SELECTED_RADIUS = 4;

/** Reads the theme's colors from CSS custom properties. */
export function readPalette(el: HTMLElement, sources: readonly { name: string }[]): Palette {
  const css = getComputedStyle(el);
  const v = (name: string, fallback: string) => css.getPropertyValue(name).trim() || fallback;
  const muted = v('--muted', '#637083');
  return {
    text: v('--text', '#1f2937'),
    muted,
    border: v('--border', '#dde1e7'),
    accent: v('--accent', '#2563eb'),
    danger: v('--danger', '#dc2626'),
    warn: v('--warn', '#b45309'),
    stripe: v('--accent-soft', '#e0eaff'),
    source: (name) => {
      const cls = sourceColorClass(sources, name);
      return cls === 'src-other' ? v('--src-other', muted) : v(`--src-${cls.slice('src-c'.length)}`, muted);
    },
  };
}

export function drawTimeline(ctx: CanvasRenderingContext2D, l: TimelineLayout, tl: Timeline, o: DrawOptions): void {
  ctx.clearRect(0, 0, o.width, o.axisH + o.viewHeight);
  const ticks = axisTicks(l.domain.start, l.domain.end, o.width - l.x(l.domain.start));
  drawGrid(ctx, l, ticks, o);
  const byId = new Map(tl.requests.map((r) => [r.id, r]));
  ctx.save();
  ctx.beginPath();
  ctx.rect(0, o.axisH, o.width, o.viewHeight);
  ctx.clip();
  ctx.translate(0, o.axisH - o.viewTop);
  for (const [i, row] of l.rows.entries()) {
    if (row.y + row.height < o.viewTop || row.y > o.viewTop + o.viewHeight) continue;
    const r = byId.get(row.requestId);
    if (r) drawRow(ctx, l, row, r, i, o);
  }
  ctx.restore();
  drawAxisLabels(ctx, l, ticks, o);
}

function drawRow(ctx: CanvasRenderingContext2D, l: TimelineLayout, row: RowLayout, r: TimelineRequest, index: number, o: DrawOptions) {
  const p = o.palette;
  if (index % 2 === 1) {
    ctx.globalAlpha = 0.35;
    ctx.fillStyle = p.stripe;
    ctx.fillRect(0, row.y, o.width, row.height);
    ctx.globalAlpha = 1;
  }
  drawLabel(ctx, l, row, r, o);
  for (const span of rowHttp(r, row, o.httpSource)) {
    const [x0, x1] = barExtent(l, row, span.start, span.end);
    const t = row.tracks.http;
    ctx.fillStyle = p.source(o.httpSource ?? '');
    if (span.exact) {
      ctx.globalAlpha = 0.55;
      ctx.fillRect(x0, t.y, x1 - x0, t.h);
      ctx.globalAlpha = 1;
    } else {
      ctx.setLineDash([3, 2]);
      ctx.strokeStyle = p.muted;
      ctx.strokeRect(x0 + 0.5, t.y + 0.5, x1 - x0 - 1, t.h - 1);
      ctx.setLineDash([]);
    }
  }
  for (const [ji, job] of r.jobs.entries()) {
    const track = row.tracks.jobs[ji];
    if (track.h <= 0) continue;
    for (const a of job.attempts) drawAttempt(ctx, l, row, a, track.y, track.h, p);
  }
  for (const tick of rowTicks(r, row, o.minLevel)) {
    const x = Math.round(l.x(tick.t - row.origin)) + 0.5;
    const err = tick.level >= LEVEL_ERROR;
    const t = row.tracks.ticks;
    ctx.strokeStyle = err ? p.danger : p.source(tick.source);
    ctx.globalAlpha = tick.level <= LEVEL_DEBUG ? 0.45 : 1;
    ctx.lineWidth = err ? 2 : 1;
    ctx.beginPath();
    ctx.moveTo(x, err ? t.y - 1 : t.y + 1);
    ctx.lineTo(x, err ? t.y + t.h + 1 : t.y + t.h - 1);
    ctx.stroke();
    ctx.globalAlpha = 1;
    ctx.lineWidth = 1;
    if (tick.row === o.selectedRow) {
      ctx.strokeStyle = p.accent;
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(x, t.y + t.h / 2, SELECTED_RADIUS + 1, 0, Math.PI * 2);
      ctx.stroke();
      ctx.lineWidth = 1;
    }
  }
}

function drawLabel(ctx: CanvasRenderingContext2D, l: TimelineLayout, row: RowLayout, r: TimelineRequest, o: DrawOptions) {
  const p = o.palette;
  const gutter = l.x(l.domain.start) - 8;
  ctx.font = l.mode === 'stacked' ? MONO : FONT;
  ctx.textBaseline = 'middle';
  const y = row.y + Math.min(row.height, 20) / 2;
  let text = row.label;
  let x = 6;
  if (l.mode === 'stacked' && o.incomplete.has(r.id)) {
    ctx.fillStyle = p.warn;
    ctx.fillText('⚠', x, y);
    x += 14;
  }
  if (l.mode === 'stacked' && r.errors > 0) {
    ctx.fillStyle = p.danger;
    ctx.fillText('●', x, y);
    x += 12;
  }
  ctx.fillStyle = l.mode === 'stacked' ? p.accent : p.text;
  while (text.length > 4 && ctx.measureText(text).width > gutter - x) text = text.slice(0, -2);
  if (text !== row.label) text = text.slice(0, -1) + '…';
  ctx.fillText(text, x, y);
}

function drawAttempt(ctx: CanvasRenderingContext2D, l: TimelineLayout, row: RowLayout, a: Attempt, y: number, h: number, p: Palette) {
  const [x0, x1] = barExtent(l, row, a.start, a.end);
  const color = a.status === 'failed' ? p.danger : a.status === 'open' ? p.muted : p.accent;
  ctx.fillStyle = color;
  ctx.globalAlpha = a.status === 'open' ? 0.25 : 0.8;
  ctx.fillRect(x0, y, x1 - x0, h);
  ctx.globalAlpha = 1;
  if (a.status === 'open' || a.openStart) hatch(ctx, x0, y, x1 - x0, h, color);
  if (a.openStart) edge(ctx, x0, y, h, color);
  if (a.openEnd) edge(ctx, x1, y, h, color);
}

function hatch(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, color: string) {
  ctx.save();
  ctx.beginPath();
  ctx.rect(x, y, w, h);
  ctx.clip();
  ctx.strokeStyle = color;
  ctx.globalAlpha = 0.7;
  ctx.beginPath();
  for (let i = x - h; i < x + w; i += HATCH_STEP) {
    ctx.moveTo(i, y + h);
    ctx.lineTo(i + h, y);
  }
  ctx.stroke();
  ctx.restore();
}

function edge(ctx: CanvasRenderingContext2D, x: number, y: number, h: number, color: string) {
  ctx.strokeStyle = color;
  ctx.setLineDash([2, 2]);
  ctx.beginPath();
  ctx.moveTo(Math.round(x) + 0.5, y - 2);
  ctx.lineTo(Math.round(x) + 0.5, y + h + 2);
  ctx.stroke();
  ctx.setLineDash([]);
}

function drawGrid(ctx: CanvasRenderingContext2D, l: TimelineLayout, ticks: number[], o: DrawOptions) {
  ctx.strokeStyle = o.palette.border;
  ctx.beginPath();
  ctx.moveTo(0, o.axisH - 0.5);
  ctx.lineTo(o.width, o.axisH - 0.5);
  for (const v of ticks) {
    const x = Math.round(l.x(v)) + 0.5;
    ctx.moveTo(x, o.axisH);
    ctx.lineTo(x, o.axisH + o.viewHeight);
  }
  ctx.stroke();
}

function drawAxisLabels(ctx: CanvasRenderingContext2D, l: TimelineLayout, ticks: number[], o: DrawOptions) {
  ctx.font = FONT;
  ctx.textBaseline = 'middle';
  ctx.fillStyle = o.palette.muted;
  const span = l.domain.end - l.domain.start;
  for (const v of ticks) {
    const label = o.aligned ? formatOffset(v) : formatClock(v, span);
    const x = Math.round(l.x(v)) + 3;
    if (x + ctx.measureText(label).width > o.width) continue;
    ctx.fillText(label, x, o.axisH / 2);
  }
  ctx.fillText(o.aligned ? 'from each Request’s start' : 'UTC', 6, o.axisH / 2);
}
