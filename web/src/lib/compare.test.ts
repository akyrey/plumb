import { describe, expect, it } from 'vitest';
import { DAY, HOUR } from './time';
import { baselineEnv, comparesWithItself, baselineWindow, canCompare, COMPARE_PRESETS, describeCompare, isValidCompare, offsetMs, type Compare } from './compare';

const win = { start: 10 * DAY, end: 10 * DAY + HOUR };

describe('baselineWindow', () => {
  it('shifts back by the range length for the previous period', () => {
    expect(baselineWindow({ kind: 'previous' }, win)).toEqual({ start: 10 * DAY - HOUR, end: 10 * DAY });
  });

  it('shifts back by a fixed amount for same time yesterday or last week', () => {
    expect(baselineWindow({ kind: 'shift', ms: DAY }, win)).toEqual({ start: 9 * DAY, end: 9 * DAY + HOUR });
    expect(baselineWindow({ kind: 'shift', ms: 7 * DAY }, win)).toEqual({ start: 3 * DAY, end: 3 * DAY + HOUR });
  });

  it('uses a custom range as given', () => {
    expect(baselineWindow({ kind: 'range', start: 1, end: 5 }, win)).toEqual({ start: 1, end: 5 });
  });

  it('keeps the same window for another Environment', () => {
    expect(baselineWindow({ kind: 'env', env: 'production' }, win)).toEqual(win);
  });
});

describe('baselineEnv and offsetMs', () => {
  it('runs in the chosen Environment, else the current one', () => {
    expect(baselineEnv({ kind: 'env', env: 'production' }, 'staging')).toBe('production');
    expect(baselineEnv({ kind: 'previous' }, 'staging')).toBe('staging');
  });

  it('is how far the baseline must move forward to line up with the current range', () => {
    expect(offsetMs({ kind: 'shift', ms: DAY }, win)).toBe(DAY);
    expect(offsetMs({ kind: 'previous' }, win)).toBe(HOUR);
    expect(offsetMs({ kind: 'range', start: 9 * DAY, end: 9 * DAY + 2 * HOUR }, win)).toBe(DAY);
    expect(offsetMs({ kind: 'env', env: 'x' }, win)).toBe(0);
  });
});

describe('presets and labels', () => {
  it('offers previous period, yesterday and last week', () => {
    expect(COMPARE_PRESETS.map((p) => p.label)).toEqual(['Previous period', 'Same time yesterday', 'Same time last week']);
  });

  it('describes each kind', () => {
    expect(describeCompare({ kind: 'previous' })).toBe('previous period');
    expect(describeCompare({ kind: 'shift', ms: DAY })).toBe('same time yesterday');
    expect(describeCompare({ kind: 'shift', ms: 7 * DAY })).toBe('same time last week');
    expect(describeCompare({ kind: 'shift', ms: 3 * HOUR })).toBe('3h earlier');
    expect(describeCompare({ kind: 'env', env: 'production' }, (n) => n.toUpperCase())).toBe('PRODUCTION');
    expect(describeCompare({ kind: 'range', start: 0, end: HOUR })).toContain('→');
  });
});

describe('isValidCompare', () => {
  const valid: Compare[] = [
    { kind: 'previous' },
    { kind: 'shift', ms: DAY },
    { kind: 'range', start: 1, end: 2 },
    { kind: 'env', env: 'production' },
  ];
  it.each(valid)('accepts %o', (c) => expect(isValidCompare(c)).toBe(true));

  it.each([null, 'previous', {}, { kind: 'nope' }, { kind: 'shift', ms: -1 }, { kind: 'shift' }, { kind: 'range', start: 5, end: 5 }, { kind: 'env', env: '' }, { kind: 'env' }])(
    'rejects %o',
    (c) => expect(isValidCompare(c)).toBe(false),
  );
});

describe('canCompare', () => {
  const step = { mode: 'query' as const, text: 'stats count(*) by route' };
  it('allows grouped, time-series and pattern steps', () => {
    expect(canCompare(step)).toBe(true);
    expect(canCompare({ ...step, text: 'stats count(*) by bin(5m)' })).toBe(true);
    expect(canCompare({ ...step, text: 'pattern @message | sort @sampleCount desc', pattern: '@message' })).toBe(true);
  });

  it('hides Compare for raw entries, Timelines, Jobs and the board', () => {
    expect(canCompare({ ...step, text: 'sort @timestamp desc' })).toBe(false);
    expect(canCompare({ ...step, mode: 'entries' })).toBe(false);
    expect(canCompare({ ...step, view: 'timeline' })).toBe(false);
    expect(canCompare({ ...step, mode: 'jobs' })).toBe(false);
    expect(canCompare({ ...step, mode: 'board' })).toBe(false);
  });
});

describe('comparesWithItself', () => {
  it('is true only for an Environment Baseline equal to the current one', () => {
    expect(comparesWithItself({ kind: 'env', env: 'staging' }, 'staging')).toBe(true);
    expect(comparesWithItself({ kind: 'env', env: 'production' }, 'staging')).toBe(false);
    expect(comparesWithItself({ kind: 'previous' }, 'staging')).toBe(false);
  });
});
