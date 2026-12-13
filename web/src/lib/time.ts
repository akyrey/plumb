/** A time range: relative ("last N ms", resolved at run time) or absolute. */
export type TimeRange = { kind: 'relative'; ms: number } | { kind: 'absolute'; start: number; end: number };

export const MINUTE = 60_000;
export const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;

export const PRESETS: { label: string; ms: number }[] = [
  { label: '5m', ms: 5 * MINUTE },
  { label: '15m', ms: 15 * MINUTE },
  { label: '1h', ms: HOUR },
  { label: '3h', ms: 3 * HOUR },
  { label: '12h', ms: 12 * HOUR },
  { label: '24h', ms: DAY },
  { label: '3d', ms: 3 * DAY },
  { label: '7d', ms: 7 * DAY },
  { label: '14d', ms: 14 * DAY },
];

export function resolve(r: TimeRange, now = Date.now()): { start: number; end: number } {
  return r.kind === 'relative' ? { start: now - r.ms, end: now } : { start: r.start, end: r.end };
}

export function span(r: TimeRange): number {
  const { start, end } = resolve(r, 0);
  return end - start;
}

export function formatSpan(ms: number): string {
  if (ms % DAY === 0) return `${ms / DAY}d`;
  if (ms % HOUR === 0) return `${ms / HOUR}h`;
  if (ms % MINUTE === 0) return `${ms / MINUTE}m`;
  return `${Math.round(ms / 1000)}s`;
}

export function describeRange(r: TimeRange): string {
  if (r.kind === 'relative') return `Last ${formatSpan(r.ms)}`;
  return `${formatTime(r.start)} → ${formatTime(r.end)}`;
}

/** Formats epoch ms as "YYYY-MM-DD HH:MM:SS" in local time. */
export function formatTime(ms: number): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

/** Parses an Insights timestamp ("2026-12-11 23:23:13.574", UTC) to epoch ms. */
export function parseInsightsTime(s: string): number {
  const iso = s.trim().replace(' ', 'T');
  const ms = Date.parse(/[zZ]|[+-]\d\d:?\d\d$/.test(iso) ? iso : `${iso}Z`);
  return Number.isNaN(ms) ? NaN : ms;
}

/** Parses an Insights bin size ("5m", "1h", "30s") to ms. */
export function parseBin(bin: string): number {
  const m = /^(\d+)(ms|s|m|h|d)$/.exec(bin.trim());
  if (!m) return NaN;
  const n = Number(m[1]);
  const unit = { ms: 1, s: 1000, m: MINUTE, h: HOUR, d: DAY }[m[2] as 'ms' | 's' | 'm' | 'h' | 'd'];
  return n * unit;
}

/** Converts a datetime-local input value to epoch ms (local time). */
export function fromLocalInput(v: string): number {
  return new Date(v).getTime();
}

export function toLocalInput(ms: number): string {
  return formatTime(ms).replace(' ', 'T').slice(0, 16);
}
