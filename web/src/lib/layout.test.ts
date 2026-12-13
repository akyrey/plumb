import { describe, expect, it } from 'vitest';
import { clampSize, defaultLayout, dragSize, parseLayout, SIZE_SPECS, withCollapsed, withSize } from './layout';

describe('layout', () => {
  it('starts expanded with the initial sizes', () => {
    const l = defaultLayout();
    expect(l.collapsed.sidebar).toBe(false);
    expect(l.sizes.sidebar).toBe(SIZE_SPECS.sidebar.initial);
    expect(l.sizes.editor).toBeNull();
  });

  it('clamps sizes to the minimum and to a fraction of the viewport', () => {
    expect(clampSize('sidebar', 10, 1000)).toBe(SIZE_SPECS.sidebar.min);
    expect(clampSize('sidebar', 900, 1000)).toBe(500);
    expect(clampSize('sidebar', 300.4, 1000)).toBe(300);
    // A tiny viewport never pushes the maximum below the minimum.
    expect(clampSize('tail', 500, 50)).toBe(SIZE_SPECS.tail.min);
  });

  it('applies drag deltas, inverted for panels growing against the pointer', () => {
    expect(dragSize('histogram', 110, 40, false, 1000)).toBe(150);
    expect(dragSize('tail', 280, -40, true, 1000)).toBe(320);
    expect(dragSize('detail', 480, 1000, true, 1000)).toBe(SIZE_SPECS.detail.min);
  });

  it('parses stored layouts and ignores malformed values', () => {
    const raw = JSON.stringify({
      collapsed: { sidebar: true, histogram: 'yes', bogus: true },
      sizes: { tail: 400.6, detail: 5, series: 'big', editor: null },
    });
    const l = parseLayout(raw);
    expect(l.collapsed.sidebar).toBe(true);
    expect(l.collapsed.histogram).toBe(false);
    expect(l.sizes.tail).toBe(401);
    expect(l.sizes.detail).toBe(SIZE_SPECS.detail.initial);
    expect(l.sizes.series).toBe(SIZE_SPECS.series.initial);
    expect(l).not.toHaveProperty('collapsed.bogus');
  });

  it('falls back to defaults for missing or broken storage', () => {
    expect(parseLayout(null)).toEqual(defaultLayout());
    expect(parseLayout('{not json')).toEqual(defaultLayout());
    expect(parseLayout('42')).toEqual(defaultLayout());
  });

  it('updates without mutating the previous state', () => {
    const a = defaultLayout();
    const b = withCollapsed(a, 'tail', true);
    const c = withSize(b, 'tail', 333);
    expect(a.collapsed.tail).toBe(false);
    expect(b.sizes.tail).toBe(SIZE_SPECS.tail.initial);
    expect(c.collapsed.tail).toBe(true);
    expect(c.sizes.tail).toBe(333);
  });
});
