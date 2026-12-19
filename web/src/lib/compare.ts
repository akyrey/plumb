// Compare (DECISIONS D54): what a step's result is compared against, its
// Baseline. Pure; trail.ts stores it on the step (Step.compare), and
// compareJoin.ts lines the two results up.

import { DAY, formatSpan, formatTime } from './time';
import { isAggregating } from './insightsText';

/** The Baseline of a step: another time range of the same length, a custom range, or another Environment. */
export type Compare =
  /** The range just before the current one, of the same length. */
  | { kind: 'previous' }
  /** The current range moved back by ms (a day, a week). */
  | { kind: 'shift'; ms: number }
  /** A custom absolute range (epoch ms). */
  | { kind: 'range'; start: number; end: number }
  /** The same range in another Environment. */
  | { kind: 'env'; env: string };

export interface Window {
  start: number;
  end: number;
}

const WEEK = 7 * DAY;

export const COMPARE_PRESETS: readonly { id: string; label: string; compare: Compare }[] = [
  { id: 'previous', label: 'Previous period', compare: { kind: 'previous' } },
  { id: 'day', label: 'Same time yesterday', compare: { kind: 'shift', ms: DAY } },
  { id: 'week', label: 'Same time last week', compare: { kind: 'shift', ms: WEEK } },
];

/** The window the Baseline runs over, given the window the current result ran over. */
export function baselineWindow(c: Compare, current: Window): Window {
  switch (c.kind) {
    case 'previous': {
      const len = current.end - current.start;
      return { start: current.start - len, end: current.start };
    }
    case 'shift':
      return { start: current.start - c.ms, end: current.end - c.ms };
    case 'range':
      return { start: c.start, end: c.end };
    case 'env':
      return current;
  }
}

/** The Environment the Baseline runs in. */
export function baselineEnv(c: Compare, currentEnv: string): string {
  return c.kind === 'env' ? c.env : currentEnv;
}

/** An Environment Baseline equal to the Environment shown would compare the step with itself. */
export function comparesWithItself(c: Compare, currentEnv: string): boolean {
  return c.kind === 'env' && c.env === currentEnv;
}

/** How far the Baseline's times move forward to line up with the current range (ms). */
export function offsetMs(c: Compare, current: Window): number {
  return current.start - baselineWindow(c, current).start;
}

/** Short words for the Baseline: "previous period", "same time yesterday", an Environment's label. */
export function describeCompare(c: Compare, envLabel: (name: string) => string = (n) => n): string {
  switch (c.kind) {
    case 'previous':
      return 'previous period';
    case 'shift':
      if (c.ms === DAY) return 'same time yesterday';
      if (c.ms === WEEK) return 'same time last week';
      return `${formatSpan(c.ms)} earlier`;
    case 'range':
      return `${formatTime(c.start)} → ${formatTime(c.end)}`;
    case 'env':
      return envLabel(c.env);
  }
}

/** Shape-checks a Compare from an untrusted link. */
export function isValidCompare(v: unknown): v is Compare {
  if (!v || typeof v !== 'object') return false;
  const c = v as Record<string, unknown>;
  switch (c.kind) {
    case 'previous':
      return true;
    case 'shift':
      return typeof c.ms === 'number' && Number.isFinite(c.ms) && c.ms > 0;
    case 'range':
      return typeof c.start === 'number' && typeof c.end === 'number' && Number.isFinite(c.start) && Number.isFinite(c.end) && c.end > c.start;
    case 'env':
      return typeof c.env === 'string' && c.env !== '';
    default:
      return false;
  }
}

/** The parts of a step that decide whether it can be compared. */
export interface ComparableStep {
  mode: string;
  text: string;
  view?: string;
  pattern?: string;
}

/**
 * Compare is offered on steps that aggregate (stats, with or without bin(),
 * and Message Patterns). Raw entries have nothing to join on, so a step
 * listing them is grouped first (Group by, Group by pattern).
 */
export function canCompare(s: ComparableStep): boolean {
  if (s.mode !== 'query' || s.view === 'timeline') return false;
  return !!s.pattern || isAggregating(s.text);
}
