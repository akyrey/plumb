import { describe, expect, it } from 'vitest';
import { SOURCE_COLOR_COUNT, sourceColorClass } from './sourceColors';

const named = (...names: string[]) => names.map((name) => ({ name }));
const classes = (sources: { name: string }[]) => sources.map((s) => sourceColorClass(sources, s.name));

describe('sourceColorClass', () => {
  it('gives each Log Source its own palette color', () => {
    const sources = named('access', 'gateway', 'application', 'jobs', 'audit');
    const got = classes(sources);
    expect(new Set(got).size).toBe(sources.length);
    for (const c of got) expect(c).toMatch(/^src-c[1-8]$/);
  });

  it('keeps a color when a source is added or the list is reordered', () => {
    const before = named('access', 'gateway', 'application');
    const after = named('jobs', 'access', 'application', 'gateway');
    for (const { name } of before) {
      expect(sourceColorClass(after, name)).toBe(sourceColorClass(before, name));
    }
  });

  it('still colors every source past the end of the palette', () => {
    const many = named(...Array.from({ length: SOURCE_COLOR_COUNT + 3 }, (_, i) => `s${i}`));
    expect(new Set(classes(many.slice(0, SOURCE_COLOR_COUNT))).size).toBe(SOURCE_COLOR_COUNT);
    for (const c of classes(many)) expect(c).toMatch(/^src-c[1-8]$/);
  });

  it('greys out entries no Log Source matches', () => {
    const sources = named('access');
    expect(sourceColorClass(sources, 'other')).toBe('src-other');
    expect(sourceColorClass(sources, undefined)).toBe('src-other');
    expect(sourceColorClass(sources, 'removed')).toBe('src-other');
  });
});
